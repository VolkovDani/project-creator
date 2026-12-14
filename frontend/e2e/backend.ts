import { once } from 'node:events';
import { createServer, type IncomingMessage, request, type ServerResponse } from 'node:http';
import type { VariablesOf } from '@graphql-typed-document-node/core';
import { test as base, type TestInfo } from '@playwright/test';
import { backendPort, goGraphQL, goHeaders } from './backend-env';

export { goGraphQL, goHeaders };

// Existing fixtures exercise local installations. Gateway scenarios override the
// viewer explicitly. Real backend responses always bypass this stub.
const localAccess = {
  login: '',
  gateway: false,
  systemAdmin: false,
  canCreateProjects: true,
  revision: '0',
};
type Documents = typeof import('../lib/generated');
type DocumentName = Extract<keyof Documents, `${string}Document`>;
type Payload = {
  [K in DocumentName]: {
    operationName: K extends `${infer Name}Document` ? Name : never;
    query: string;
    variables: VariablesOf<Documents[K]> & Record<string, unknown>;
  };
}[DocumentName];

type Handler = (route: {
  payload: Payload;
  headers: IncomingMessage['headers'];
  fulfill: (reply: {
    json?: unknown;
    status?: number;
    headers?: Record<string, string>;
  }) => Promise<void>;
  fallback: () => Promise<void>;
  abort: () => Promise<void>;
}) => void | Promise<void>;

type Backend = {
  handlers: Handler[];
  requests: ((payload: Payload) => void)[];
  responses: ((payload: Payload, json: unknown) => void)[];
};

const backends = new WeakMap<TestInfo, Backend>();

function current() {
  const backend = backends.get(test.info());
  if (!backend) throw Error('Missing backend fixture');
  return backend;
}

export function mockBackend(handler: Handler) {
  current().handlers.push(handler);
}

export function observeBackend(listener: (payload: Payload) => void) {
  current().requests.push(listener);
}

export function waitForBackendRequest(match: (payload: Payload) => boolean) {
  return new Promise<Payload>((resolve) => {
    observeBackend((payload) => {
      if (match(payload)) resolve(payload);
    });
  });
}

export function waitForBackendResponse(match: (payload: Payload) => boolean) {
  return new Promise<unknown>((resolve) => {
    current().responses.push((payload, json) => {
      if (match(payload)) resolve(json);
    });
  });
}

function forward(req: IncomingMessage, res: ServerResponse, body?: string) {
  const upstream = request(
    new URL(req.url ?? '/', goGraphQL),
    {
      method: req.method,
      headers: req.headers,
    },
    (response) => {
      res.writeHead(response.statusCode ?? 502, response.headers);
      response.pipe(res);
    },
  );
  res.on('close', () => upstream.destroy());
  upstream.on('error', () => res.destroy());
  upstream.end(body);
}

async function serve(backend: Backend, req: IncomingMessage, res: ServerResponse, live: boolean) {
  if (req.headers.authorization !== goHeaders.authorization) throw Error('Missing test token');
  if (req.url === '/events') {
    if (live && !backend.handlers.length) return forward(req, res);
    res.writeHead(200, { 'content-type': 'text/event-stream' });
    res.write(': heartbeat\n\n');
    return;
  }
  if (req.url !== '/graphql' || req.method !== 'POST') throw Error('Unexpected backend request');
  req.setEncoding('utf8');
  let body = '';
  for await (const chunk of req) body += chunk;
  const payload: Payload = JSON.parse(body);
  for (const listener of backend.requests) listener(payload);
  if (!backend.handlers.length && live) return forward(req, res, body);

  async function dispatch(index: number): Promise<void> {
    const handler = backend.handlers[index];
    if (!handler) throw Error(`Unhandled operation: ${payload.operationName}`);
    await handler({
      payload,
      headers: req.headers,
      fallback: () => dispatch(index - 1),
      async abort() {
        res.destroy();
      },
      async fulfill({ json, status = 200, headers }) {
        if (
          payload.query.includes('currentAccess') &&
          json &&
          typeof json === 'object' &&
          'data' in json &&
          json.data &&
          typeof json.data === 'object'
        ) {
          json = { ...json, data: { currentAccess: localAccess, ...json.data } };
        }
        res.writeHead(status, { 'content-type': 'application/json', ...headers });
        res.end(JSON.stringify(json));
        for (const listener of backend.responses) listener(payload, json);
      },
    });
  }
  await dispatch(backend.handlers.length - 1);
}

// Each suite uses one worker. Keep the upstream and all overrides scoped to the current test.
export const test = base.extend<{ backend: Backend }>({
  backend: [
    async ({ context }, use, info) => {
      const backend: Backend = { handlers: [], requests: [], responses: [] };
      const errors: unknown[] = [];
      context.on('request', (req) => {
        if (
          /\/graphql\/?$/.test(new URL(req.url()).pathname) ||
          /"query"\s*:\s*"(?:query|mutation)\s/.test(req.postData() ?? '')
        ) {
          errors.push(Error(`Browser sent GraphQL to ${req.url()}`));
        }
      });
      const streams = new Set<ServerResponse>();
      const server = createServer((req, res) => {
        // The next test will bind a different fixture to this port.
        res.setHeader('connection', 'close');
        if (req.url === '/events') {
          streams.add(res);
          res.once('close', () => streams.delete(res));
        }
        serve(backend, req, res, info.config.metadata.liveBackend === true).catch((error) => {
          errors.push(error);
          res.destroy();
        });
      });
      server.listen(backendPort, '127.0.0.1');
      await once(server, 'listening');
      backends.set(info, backend);
      try {
        await use(backend);
      } finally {
        backends.delete(info);
        const closed = once(server, 'close');
        server.close();
        // Flush the final chunk to Next.js before forcing any remaining connections closed.
        await Promise.all(
          [...streams].map(async (stream) => {
            const ended = once(stream, 'close');
            stream.end();
            await ended;
          }),
        );
        server.closeAllConnections();
        await closed;
      }
      if (errors.length) throw new AggregateError(errors, 'Backend fixture failed');
    },
    { auto: true },
  ],
});

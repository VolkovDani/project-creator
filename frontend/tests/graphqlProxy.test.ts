import assert from 'node:assert/strict';
import { test } from 'node:test';
import { proxyGraphQL } from '../lib/graphqlProxy.ts';

test('local proxy lets analysis finish and forwards cancellation without caller identity', async (t) => {
  const originalFetch = globalThis.fetch,
    originalTimeout = AbortSignal.timeout;
  t.mock.property(process, 'env', {
    ...process.env,
    PROJECT_CREATOR_TOKEN: 'test-token',
    PROJECT_CREATOR_IDENTITY_PROXY_TOKEN: undefined,
  });
  const controller = new AbortController();
  let signal: AbortSignal | undefined;
  try {
    // Simulate 11 seconds passing without waiting: a ten-second budget expires.
    AbortSignal.timeout = (milliseconds: number) =>
      milliseconds <= 11000 ? AbortSignal.abort() : new AbortController().signal;
    globalThis.fetch = async (_input, options) => {
      const request = new Headers(options?.headers);
      assert.equal(request.get('authorization'), 'Bearer test-token');
      assert.equal(request.get('x-user-id'), null);
      assert.equal(request.get('x-project-creator-proxy-token'), null);
      signal = options?.signal as AbortSignal;
      signal.throwIfAborted();
      return Response.json({ data: { startProjectAnalysis: { status: 'completed' } } });
    };
    const response = await proxyGraphQL(
      new Request('http://localhost/api/graphql', {
        method: 'POST',
        headers: { 'X-User-ID': 'alice', 'X-Project-Creator-Proxy-Token': 'untrusted' },
        body: JSON.stringify({ query: 'mutation{startProjectAnalysis(projectId:"p"){status}}' }),
        signal: controller.signal,
      }),
    );
    assert.equal(response.status, 200);
    assert.equal((await response.json()).data.startProjectAnalysis.status, 'completed');
    controller.abort();
    assert.equal(signal?.aborted, true);
  } finally {
    globalThis.fetch = originalFetch;
    AbortSignal.timeout = originalTimeout;
  }
});

test('proxy rejects foreign origins before forwarding private data', async () => {
  const originalFetch = globalThis.fetch;
  let calls = 0;
  try {
    globalThis.fetch = async () => {
      calls++;
      return Response.json({});
    };
    const response = await proxyGraphQL(
      new Request('http://localhost/api/graphql', {
        method: 'POST',
        headers: { origin: 'http://evil.example', host: 'localhost' },
        body: '{}',
      }),
    );
    assert.equal(response.status, 403);
    assert.equal(calls, 0);
  } finally {
    globalThis.fetch = originalFetch;
  }
});

const proxyToken = 'trusted-gateway-test-credential-123';

test('GraphQL preserves the project denial marker from the backend', async (t) => {
  t.mock.property(process, 'env', {
    ...process.env,
    PROJECT_CREATOR_TOKEN: 'backend-token',
    PROJECT_CREATOR_IDENTITY_PROXY_TOKEN: undefined,
  });
  t.mock.method(
    globalThis,
    'fetch',
    async () =>
      new Response(null, {
        status: 403,
        headers: { 'x-project-creator-access-denied': 'project' },
      }),
  );
  const response = await proxyGraphQL(
    new Request('http://localhost/api/graphql', { method: 'POST', body: '{}' }),
  );
  assert.equal(response.status, 403);
  assert.equal(response.headers.get('x-project-creator-access-denied'), 'project');
});

test('GraphQL forwards the verified identity and only its backend credential', async (t) => {
  t.mock.property(process, 'env', {
    ...process.env,
    PROJECT_CREATOR_TOKEN: 'backend-token',
    PROJECT_CREATOR_IDENTITY_PROXY_TOKEN: proxyToken,
  });
  const upstream = t.mock.method(globalThis, 'fetch', async (_url: URL, init?: RequestInit) => {
    const request = new Headers(init?.headers);
    assert.equal(request.get('authorization'), 'Bearer backend-token');
    assert.equal(request.get('x-user-id'), 'Ada-1@example.com');
    assert.equal(request.get('x-project-creator-proxy-token'), null);
    assert.equal(init?.redirect, 'error');
    return Response.json({ data: {} });
  });
  const response = await proxyGraphQL(
    new Request('http://localhost/api/graphql', {
      method: 'POST',
      headers: {
        'X-User-ID': 'Ada-1@example.com',
        'X-Project-Creator-Proxy-Token': proxyToken,
        authorization: 'Bearer untrusted',
      },
      body: '{}',
    }),
  );
  assert.equal(response.status, 200);
  assert.equal(upstream.mock.callCount(), 1);
});

test('GraphQL rejects missing, merged or malformed gateway headers without contacting Go', async (t) => {
  t.mock.property(process, 'env', {
    ...process.env,
    PROJECT_CREATOR_TOKEN: 'backend-token',
    PROJECT_CREATOR_IDENTITY_PROXY_TOKEN: proxyToken,
  });
  const upstream = t.mock.method(globalThis, 'fetch', async () => Response.json({}));
  for (const [user, token] of [
    ['', proxyToken],
    ['alice', ''],
    ['alice', proxyToken.replace('123', '456')],
    ['alice', `${proxyToken}, ${proxyToken}`],
    ['alice, bob', proxyToken],
    ['alice/bob', proxyToken],
  ]) {
    const response = await proxyGraphQL(
      new Request('http://localhost/api/graphql', {
        method: 'POST',
        headers: { 'X-User-ID': user, 'X-Project-Creator-Proxy-Token': token },
        body: '{}',
      }),
    );
    assert.equal(response.status, 401);
    assert.equal(response.headers.get('cache-control'), 'no-store');
  }
  assert.equal(upstream.mock.callCount(), 0);
});

test('GraphQL rejects an invalid configured proxy token instead of using local access', async (t) => {
  t.mock.property(process, 'env', {
    ...process.env,
    PROJECT_CREATOR_TOKEN: 'backend-token',
    PROJECT_CREATOR_IDENTITY_PROXY_TOKEN: 'short',
  });
  const upstream = t.mock.method(globalThis, 'fetch', async () => Response.json({}));
  const response = await proxyGraphQL(
    new Request('http://localhost/api/graphql', {
      method: 'POST',
      headers: { 'X-User-ID': 'alice', 'X-Project-Creator-Proxy-Token': 'short' },
      body: '{}',
    }),
  );
  assert.equal(response.status, 401);
  assert.equal(response.headers.get('cache-control'), 'no-store');
  assert.equal(upstream.mock.callCount(), 0);
});

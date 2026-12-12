import assert from 'node:assert/strict';
import test from 'node:test';
import { ProjectDetailDocument } from '../lib/generated.ts';
import { handleUI } from '../lib/handler.ts';
import { execute } from '../lib/upstream.ts';

const path = 'projects/project-detail';
function post(body: unknown, headers: Record<string, string> = {}) {
  return new Request('http://localhost/api/ui/' + path, {
    method: 'POST',
    headers: {
      'content-type': 'application/json',
      origin: 'http://localhost',
      host: 'localhost',
      ...headers,
    },
    body: JSON.stringify(body),
  });
}

test('allowlisted UI endpoints reject unknown paths, extra variables, invalid inputs and foreign origins before dispatch', async (t) => {
  const fetch = t.mock.method(globalThis, 'fetch', async () => Response.json({ data: {} }));
  for (const body of [
    { query: '{projects{id}}' },
    { id: 'a', operationName: 'ProjectDetail' },
    { variables: { id: 'a' } },
    { id: false },
    [],
    null,
  ]) {
    assert.equal((await handleUI(post(body), path)).status, 400);
  }
  for (const name of [
    'ProjectDetail',
    'constructor',
    'projects/project-list',
    'projects/no-such-operation',
  ])
    assert.equal((await handleUI(post({ id: 'p' }), name)).status, 404);
  assert.equal(
    (
      await handleUI(
        post({ input: { name: 'n', goal: 'g', description: '', workspace: 'foreign' } }),
        'projects/create-project',
      )
    ).status,
    400,
  );
  assert.equal(
    (await handleUI(post({ id: 'a' }, { origin: 'https://other.invalid' }), path)).status,
    403,
  );
  assert.equal(
    (await handleUI(post({ id: 'a' }, { 'sec-fetch-site': 'cross-site' }), path)).status,
    403,
  );
  assert.equal(
    (await handleUI(post({ id: 'a' }, { 'content-type': 'text/plain' }), path)).status,
    415,
  );
  assert.equal(fetch.mock.callCount(), 0);
});

test('server uses only configured credentials and compiled operations, never forwards raw errors or private extensions', async (t) => {
  const env = process.env.PROJECT_CREATOR_TOKEN;
  process.env.PROJECT_CREATOR_TOKEN = 'fixture-secret';
  t.after(() => {
    if (env === undefined) delete process.env.PROJECT_CREATOR_TOKEN;
    else process.env.PROJECT_CREATOR_TOKEN = env;
  });
  let status = 200;
  let received: AbortSignal | undefined;
  t.mock.method(globalThis, 'fetch', async (url: string, init: RequestInit) => {
    assert.equal(url, process.env.PROJECT_CREATOR_GRAPHQL_URL || 'http://127.0.0.1:8080/graphql');
    assert.equal(init.cache, 'no-store');
    const headers = new Headers(init.headers);
    assert.equal(headers.get('authorization'), 'Bearer fixture-secret');
    assert.equal(headers.get('cookie'), null);
    const body = JSON.parse(String(init.body));
    assert.equal(body.operationName, 'ProjectDetail');
    assert.match(body.query, /query ProjectDetail/);
    assert.deepEqual(body.variables, { id: 'p' });
    received = init.signal ?? undefined;
    return Response.json(
      status === 200
        ? {
            data: { project: null },
            extensions: { cacheTags: ['projects'], diagnostic: 'fixture-secret' },
          }
        : { errors: [{ message: 'fixture-secret' }] },
      { status, headers: { 'x-project-creator-event-id': 'cursor' } },
    );
  });
  const result = await execute(ProjectDetailDocument, { id: 'p' }, { snapshot: true });
  assert.equal(result.cursor, 'cursor');
  const request = post(
    { id: 'p' },
    { authorization: 'Bearer browser', cookie: 'identity=browser' },
  );
  const response = await handleUI(request, path);
  assert.equal(response.headers.get('cache-control'), 'private, no-store');
  assert.deepEqual(await response.json(), { data: { project: null }, tags: ['projects'] });
  assert.ok(received);
  for (status of [401, 403, 500]) {
    const failure = await handleUI(post({ id: 'p' }), path);
    assert.equal(failure.status, status === 500 ? 502 : status);
    assert.doesNotMatch(await failure.text(), /fixture-secret/);
  }
});

test('BFF mode requires a matching CSRF cookie and header for scoped submissions', async (t) => {
  const old = process.env.NEXT_PUBLIC_PROJECT_CREATOR_BFF_CSRF;
  process.env.NEXT_PUBLIC_PROJECT_CREATOR_BFF_CSRF = '1';
  t.after(() => {
    if (old === undefined) delete process.env.NEXT_PUBLIC_PROJECT_CREATOR_BFF_CSRF;
    else process.env.NEXT_PUBLIC_PROJECT_CREATOR_BFF_CSRF = old;
  });
  for (const headers of [
    {},
    { cookie: 'XSRF-TOKEN=one' },
    { cookie: 'XSRF-TOKEN=one', 'x-xsrf-token': 'two' },
  ] as Record<string, string>[]) {
    assert.equal((await handleUI(post({}, headers), path)).status, 403);
  }
  assert.equal(
    (await handleUI(post({}, { cookie: 'XSRF-TOKEN=one', 'x-xsrf-token': 'one' }), path)).status,
    400,
  );
});

test('GitLab UI uses the gateway identity, keeping cookies and workspace credentials private', async (t) => {
  const config = {
    PROJECT_CREATOR_TOKEN: 'fixture-secret',
    PROJECT_CREATOR_AUTH_MODE: 'gateway',
    PROJECT_CREATOR_GATEWAY_SECRET: 'proof',
    PROJECT_CREATOR_GATEWAY_SECRET_HEADER: 'X-Gateway-Secret',
    PROJECT_CREATOR_USER_ID_HEADER: 'X-User-ID',
  };
  const previous = Object.keys(config).map((k) => [k, process.env[k]] as const);
  Object.assign(process.env, config);
  t.after(() => {
    for (const [k, v] of previous) {
      if (v === undefined) delete process.env[k];
      else process.env[k] = v;
    }
  });
  let headers = new Headers();
  t.mock.method(globalThis, 'fetch', async (_url: string, init: RequestInit) => {
    headers = new Headers(init.headers);
    return Response.json({ data: {} });
  });
  const identity = {
    'X-User-ID': 'alice',
    'X-Gateway-Secret': 'proof',
    cookie: 'unsafe=value',
    authorization: 'browser',
  };
  const response = await handleUI(post({ projectId: 'p' }, identity), 'gitlab/git-lab-reviews');
  assert.equal(response.status, 200);
  assert.equal(headers.get('X-User-ID'), 'alice');
  assert.equal(headers.get('X-Gateway-Secret'), 'proof');
  assert.equal(headers.get('cookie'), null);
  assert.equal(headers.get('authorization'), 'Bearer fixture-secret');
  assert.equal(
    (await handleUI(post({ projectId: 'p' }, { 'X-User-ID': 'alice' }), 'gitlab/git-lab-reviews'))
      .status,
    401,
  );
});

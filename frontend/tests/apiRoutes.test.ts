import assert from 'node:assert/strict';
import { test } from 'node:test';
import { GET as events } from '../app/api/events/route.ts';

const proxyToken = 'trusted-gateway-test-credential-123';

test('SSE forwards an authenticated identity with the stream cursor', async (t) => {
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
    assert.equal(request.get('last-event-id'), 'previous-cursor');
    assert.equal(init?.redirect, 'error');
    return new Response('event: access.reset\ndata: {"schemaVersion":1}\n\n');
  });
  const response = await events(
    new Request('http://localhost/api/events', {
      headers: {
        'X-User-ID': 'Ada-1@example.com',
        'X-Project-Creator-Proxy-Token': proxyToken,
        'Last-Event-ID': 'previous-cursor',
      },
    }),
  );
  assert.equal(response.status, 200);
  assert.match(await response.text(), /access\.reset/);
  assert.equal(upstream.mock.callCount(), 1);
});

test('SSE denies a caller identity without a gateway credential', async (t) => {
  t.mock.property(process, 'env', {
    ...process.env,
    PROJECT_CREATOR_TOKEN: 'backend-token',
    PROJECT_CREATOR_IDENTITY_PROXY_TOKEN: proxyToken,
  });
  const upstream = t.mock.method(globalThis, 'fetch', async () => new Response('stream'));
  const response = await events(
    new Request('http://localhost/api/events', { headers: { 'X-User-ID': 'alice' } }),
  );
  assert.equal(response.status, 401);
  assert.equal(response.headers.get('cache-control'), 'no-store');
  assert.equal(upstream.mock.callCount(), 0);
});

test('health returns only Go status and sends no identity headers', async (t) => {
  const { GET: health } = await import('../app/api/health/route.ts');
  t.mock.property(process, 'env', {
    ...process.env,
    PROJECT_CREATOR_TOKEN: 'backend-token',
    PROJECT_CREATOR_IDENTITY_PROXY_TOKEN: proxyToken,
    PROJECT_CREATOR_GRAPHQL_URL: 'http://go:8080/graphql?discard=1',
  });
  const upstream = t.mock.method(globalThis, 'fetch', async (url: URL, init?: RequestInit) => {
    assert.equal(String(url), 'http://go:8080/healthz');
    const request = new Headers(init?.headers);
    assert.equal(request.get('authorization'), 'Bearer backend-token');
    assert.equal(request.get('x-user-id'), null);
    assert.equal(request.get('x-project-creator-proxy-token'), null);
    assert.equal(init?.redirect, 'error');
    return new Response('backend details', { status: 503 });
  });
  const response = await health(new Request('http://localhost/api/health'));
  assert.equal(response.status, 503);
  assert.equal(response.headers.get('cache-control'), 'no-store');
  assert.equal(await response.text(), '');
  assert.equal(upstream.mock.callCount(), 1);
});

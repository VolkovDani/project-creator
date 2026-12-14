import assert from 'node:assert/strict';
import { test } from 'node:test';
import examples from '../../contracts/gateway.fixtures.json';
import { GET } from '../app/api/events/route.ts';
import { gatewayHeaders } from '../lib/gateway';
import { handleUI } from '../lib/handler.ts';

test('gateway accepts only its configured identity and secret on UI and SSE routes', async () => {
  const settings = {
    PROJECT_CREATOR_AUTH_MODE: 'gateway',
    PROJECT_CREATOR_TOKEN: 'internal',
    PROJECT_CREATOR_USER_ID_HEADER: 'X-Login',
    PROJECT_CREATOR_GATEWAY_SECRET_HEADER: 'X-Proxy',
    PROJECT_CREATOR_GATEWAY_SECRET: 'trusted',
  };
  const previous = Object.keys(settings).map((k) => [k, process.env[k]] as const);
  const original = globalThis.fetch;
  try {
    Object.assign(process.env, settings);
    for (const { login, valid } of examples) {
      assert.equal(
        !!gatewayHeaders(new Headers({ 'x-login': login, 'x-proxy': 'trusted' })),
        valid,
      );
    }
    const received: Headers[] = [];
    globalThis.fetch = async (_, options) => {
      received.push(new Headers(options?.headers));
      return Response.json({ data: { currentAccess: { login: 'test' } } });
    };
    const call = (events: boolean, headers: Record<string, string>) => {
      const url = `http://localhost/api/${events ? 'events' : 'ui/access/current-access'}`;
      const request = new Request(url, {
        method: events ? 'GET' : 'POST',
        headers: {
          host: 'localhost',
          origin: 'http://localhost',
          'content-type': 'application/json',
          'x-user-id': 'spoof',
          cookie: 'session=local',
          ...headers,
        },
        body: events ? undefined : '{}',
      });
      return events ? GET(request) : handleUI(request, 'access/current-access');
    };
    for (const stream of [false, true]) {
      for (const bad of [
        {},
        { 'x-login': 'test' },
        { 'x-login': 'a,b', 'x-proxy': 'trusted' },
        { 'x-login': 'test', 'x-proxy': 'bad' },
      ] as Record<string, string>[]) {
        assert.equal((await call(stream, bad)).status, 401);
      }
      assert.equal((await call(stream, { 'x-login': 'Test', 'x-proxy': 'trusted' })).status, 200);
    }
    assert.equal(received.length, 2);
    for (const h of received) {
      assert.equal(h.get('authorization'), 'Bearer internal');
      assert.equal(h.get('x-user-id'), null);
      assert.equal(h.get('x-login'), 'Test');
      assert.equal(h.get('x-proxy'), 'trusted');
      assert.equal(h.get('cookie'), null);
    }
  } finally {
    globalThis.fetch = original;
    for (const [k, v] of previous) {
      if (v === undefined) delete process.env[k];
      else process.env[k] = v;
    }
  }
});

test('gateway protects HTML pages while keeping the Compose liveness probe independent of logins', async () => {
  const { proxy } = await import('../proxy');
  const { NextRequest } = await import('next/server');
  const mode = process.env.PROJECT_CREATOR_AUTH_MODE;
  try {
    process.env.PROJECT_CREATOR_AUTH_MODE = 'gateway';
    for (const route of ['/', '/projects/new', '/api/health-extra'])
      assert.equal(proxy(new NextRequest(`http://localhost${route}`)).status, 401);
    assert.equal(proxy(new NextRequest('http://localhost/api/health')).status, 200);
  } finally {
    if (mode === undefined) delete process.env.PROJECT_CREATOR_AUTH_MODE;
    else process.env.PROJECT_CREATOR_AUTH_MODE = mode;
  }
});

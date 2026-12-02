import assert from 'node:assert/strict';
import test from 'node:test';
import { setImmediate } from 'node:timers/promises';
import { parse } from 'graphql';
import { clientCache, clientSessionVersion, query } from '../lib/client.ts';
import { InfiniteStore, offsetConnection } from '../lib/infinite.ts';
import { connectLive, resetSession } from '../lib/live.ts';

test('a project permission denial keeps the authenticated browser session', async (t) => {
  resetSession();
  const version = clientSessionVersion();
  t.mock.method(
    globalThis,
    'fetch',
    async () =>
      new Response(null, {
        status: 403,
        headers: { 'x-project-creator-access-denied': 'project' },
      }),
  );
  await assert.rejects(query(parse('{project(id:"private"){id}}'), {}));
  assert.equal(clientSessionVersion(), version);
});

test('disconnect delivers acknowledged invalidations to retained lists once across replay', async (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const cursors: Array<string | null> = [];
  let stream: ReadableStreamDefaultController<Uint8Array> | undefined;
  t.mock.method(globalThis, 'fetch', async (_url: string, init: RequestInit) => {
    cursors.push(new Headers(init.headers).get('Last-Event-ID'));
    return new Response(
      new ReadableStream<Uint8Array>({
        start(controller) {
          stream = controller;
          init.signal?.addEventListener('abort', () => controller.close(), { once: true });
        },
      }),
    );
  });
  const affected = new InfiniteStore<{ id: string }>('a', ['project:a']);
  const unrelated = new InfiniteStore<{ id: string }>('b', ['project:b']);
  t.after(() => {
    affected.dispose();
    unrelated.dispose();
  });
  const load = t.mock.fn(async () => offsetConnection([{ id: 'updated' }], null, 1));
  const initial = async () => offsetConnection([{ id: 'initial' }], null, 1);
  await affected.loadFirst(initial);
  await unrelated.loadFirst(initial);
  const frame = new TextEncoder().encode(
    'id: 42\nevent: cache.invalidate\ndata: {"schemaVersion":1,"keys":["project:a"]}\n\n',
  );
  const disconnect = connectLive();
  assert.ok(stream);
  stream.enqueue(frame);
  stream.enqueue(frame);
  await setImmediate();
  t.mock.timers.tick(49);
  disconnect();

  const stop = connectLive();
  t.after(stop);
  assert.deepEqual(cursors, [null, '42']);
  await affected.loadFirst(load);
  await unrelated.loadFirst(load);
  assert.deepEqual(affected.snapshot().rows, [{ id: 'updated' }]);
  assert.deepEqual(unrelated.snapshot().rows, [{ id: 'initial' }]);

  stream.enqueue(frame);
  await setImmediate();
  t.mock.timers.tick(50);
  await affected.refreshIfStale(load);
  assert.equal(load.mock.callCount(), 1);
});

test('a managed stream clears displayed rows and racing reads and receives later events', async (t) => {
  resetSession();
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const cursors: Array<string | null> = [];
  let stream: ReadableStreamDefaultController<Uint8Array> | undefined;
  let finishRead: ((response: Response) => void) | undefined;
  t.mock.method(globalThis, 'fetch', async (url: string, init: RequestInit) => {
    if (url === '/api/graphql')
      return new Promise<Response>((resolve) => {
        finishRead = resolve;
      });
    cursors.push(new Headers(init.headers).get('Last-Event-ID'));
    return new Response(
      new ReadableStream<Uint8Array>({
        start(controller) {
          stream = controller;
        },
      }),
    );
  });
  const list = new InfiniteStore<{ id: string }>('projects', ['projects']);
  t.after(() => list.dispose());
  await list.loadFirst(async () => offsetConnection([{ id: 'old-project' }], null, 1));
  const read = query(parse('{ projects(limit:20,offset:0){id} }'), {});
  const discardRead = assert.rejects(read, /session changed/);
  const stop = connectLive();
  t.after(stop);
  const encode = (frame: string) => new TextEncoder().encode(frame);
  assert.ok(stream);
  stream.enqueue(encode('event: access.reset\ndata: {"schemaVersion":1}\n\n'));
  await setImmediate();
  assert.deepEqual(list.snapshot().rows, []);
  assert.ok(finishRead);
  finishRead(Response.json({ data: { projects: [{ id: 'old-project' }] } }));
  await discardRead;

  let invalidations = 0;
  let clearWithoutReload = 0;
  const unsubscribe = clientCache.subscribe(['projects'], (clear, reload) => {
    if (!clear) invalidations++;
    if (clear && !reload) clearWithoutReload++;
  });
  t.after(unsubscribe);
  stream.enqueue(
    encode('id: 42\nevent: cache.invalidate\ndata: {"schemaVersion":1,"keys":["projects"]}\n\n'),
  );
  await setImmediate();
  t.mock.timers.tick(50);
  assert.equal(invalidations, 1);
  await list.loadFirst(async () => offsetConnection([{ id: 'current-project' }], null, 1));
  stream.close();
  await setImmediate();
  assert.deepEqual(list.snapshot().rows, []);
  assert.equal(clearWithoutReload, 1);
  assert.deepEqual(cursors, [null]);
  t.mock.timers.tick(500);
  await setImmediate();
  assert.deepEqual(cursors, [null, null]);
});

test('an unauthorized live response clears displayed data and stops retries', async (t) => {
  resetSession();
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const upstream = t.mock.method(
    globalThis,
    'fetch',
    async () => new Response(null, { status: 403 }),
  );
  const list = new InfiniteStore<{ id: string }>('projects', ['projects']);
  t.after(() => list.dispose());
  await list.loadFirst(async () => offsetConnection([{ id: 'old-project' }], null, 1));
  const updates: Array<[boolean, boolean]> = [];
  t.after(clientCache.subscribe(['projects'], (clear, reload) => updates.push([clear, reload])));
  const stop = connectLive();
  t.after(stop);
  await setImmediate();
  assert.deepEqual(list.snapshot().rows, []);
  assert.deepEqual(updates, [[true, false]]);
  t.mock.timers.tick(1000);
  await setImmediate();
  assert.equal(upstream.mock.callCount(), 1);
});

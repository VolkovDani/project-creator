import assert from 'node:assert/strict';
import test from 'node:test';
import { setImmediate } from 'node:timers/promises';
import { InfiniteStore, offsetConnection } from '../lib/infinite.ts';
import { connectLive } from '../lib/live.ts';

test('disconnect delivers acknowledged invalidations to retained lists once across replay', async (t) => {
  const prefix = process.env.NEXT_PUBLIC_PROJECT_CREATOR_BASE_PATH;
  process.env.NEXT_PUBLIC_PROJECT_CREATOR_BASE_PATH = '/project-creator';
  t.after(() => {
    if (prefix === undefined) delete process.env.NEXT_PUBLIC_PROJECT_CREATOR_BASE_PATH;
    else process.env.NEXT_PUBLIC_PROJECT_CREATOR_BASE_PATH = prefix;
  });
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const paths: string[] = [];
  const cursors: Array<string | null> = [];
  let stream: ReadableStreamDefaultController<Uint8Array> | undefined;
  t.mock.method(globalThis, 'fetch', async (url: string, init: RequestInit) => {
    paths.push(url);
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
  assert.deepEqual(paths, ['/project-creator/api/events', '/project-creator/api/events']);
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

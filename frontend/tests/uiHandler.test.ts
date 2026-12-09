import assert from 'node:assert/strict';
import { test } from 'node:test';
import { handleUI } from '../lib/handler.ts';

test('scoped handler lets analysis finish after 10 seconds and forwards cancellation', async () => {
  const originalFetch = globalThis.fetch,
    originalTimeout = AbortSignal.timeout;
  const oldToken = process.env.PROJECT_CREATOR_TOKEN;
  process.env.PROJECT_CREATOR_TOKEN = 'test-token';
  const controller = new AbortController();
  let signal: AbortSignal | undefined;
  try {
    // Simulate 11 seconds passing without waiting: a ten-second budget expires.
    AbortSignal.timeout = (milliseconds: number) =>
      milliseconds <= 11000 ? AbortSignal.abort() : new AbortController().signal;
    globalThis.fetch = async (_input, options) => {
      signal = options?.signal as AbortSignal;
      signal.throwIfAborted();
      return Response.json({ data: { startProjectAnalysis: { status: 'completed' } } });
    };
    const response = await handleUI(
      new Request('http://localhost/api/ui/analysis/start-project-analysis', {
        method: 'POST',
        headers: {
          origin: 'http://localhost',
          host: 'localhost',
          'content-type': 'application/json',
        },
        body: JSON.stringify({ projectId: 'p', mode: 'all' }),
        signal: controller.signal,
      }),
      'analysis/start-project-analysis',
    );
    assert.equal(response.status, 200);
    assert.equal((await response.json()).data.startProjectAnalysis.status, 'completed');
    controller.abort();
    assert.equal(signal?.aborted, true);
  } finally {
    globalThis.fetch = originalFetch;
    AbortSignal.timeout = originalTimeout;
    if (oldToken === undefined) delete process.env.PROJECT_CREATOR_TOKEN;
    else process.env.PROJECT_CREATOR_TOKEN = oldToken;
  }
});

test('scoped handler rejects foreign origins before forwarding private data', async () => {
  const originalFetch = globalThis.fetch;
  let calls = 0;
  try {
    globalThis.fetch = async () => {
      calls++;
      return Response.json({});
    };
    const response = await handleUI(
      new Request('http://localhost/api/ui/analysis/start-project-analysis', {
        method: 'POST',
        headers: { origin: 'http://evil.example', host: 'localhost' },
        body: '{}',
      }),
      'analysis/start-project-analysis',
    );
    assert.equal(response.status, 403);
    assert.equal(calls, 0);
  } finally {
    globalThis.fetch = originalFetch;
  }
});

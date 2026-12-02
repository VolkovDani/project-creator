import { backendURL, identityProxyHeaders, noStore } from '../../../lib/backendProxy.ts';

export const dynamic = 'force-dynamic';
export async function GET(request: Request) {
  const origin = request.headers.get('origin');
  if (origin) {
    try {
      if (new URL(origin).host !== request.headers.get('host'))
        return new Response(null, { status: 403, headers: noStore });
    } catch {
      return new Response(null, { status: 403, headers: noStore });
    }
  }
  if (request.headers.get('sec-fetch-site') === 'cross-site')
    return new Response(null, { status: 403, headers: noStore });
  const headers = identityProxyHeaders(request);
  if (!headers) return new Response(null, { status: 401, headers: noStore });
  const token = process.env.PROJECT_CREATOR_TOKEN;
  if (!token) return new Response(null, { status: 503, headers: noStore });
  headers.set('accept', 'text/event-stream');
  headers.set('authorization', `Bearer ${token}`);
  const abort = new AbortController();
  const cursor = request.headers.get('last-event-id');
  if (cursor) headers.set('Last-Event-ID', cursor);
  try {
    const response = await fetch(backendURL('/events'), {
      headers,
      cache: 'no-store',
      redirect: 'error',
      signal: AbortSignal.any([request.signal, abort.signal]),
    });
    if (!response.ok || !response.body) {
      abort.abort();
      return new Response(null, { status: response.status, headers: noStore });
    }
    const reader = response.body.getReader();
    const body = new ReadableStream({
      async pull(controller) {
        try {
          const { done, value } = await reader.read();
          if (done) controller.close();
          else controller.enqueue(value);
        } catch (error) {
          controller.error(error);
          abort.abort();
        }
      },
      async cancel() {
        abort.abort();
        await reader.cancel().catch(() => {});
      },
    });
    return new Response(body, {
      headers: {
        'content-type': 'text/event-stream',
        'cache-control': 'no-store, no-transform',
        'x-accel-buffering': 'no',
      },
    });
  } catch {
    return new Response(null, { status: 502, headers: noStore });
  }
}

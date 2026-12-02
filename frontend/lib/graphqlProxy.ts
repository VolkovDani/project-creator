import { backendURL, identityProxyHeaders, noStore } from './backendProxy.ts';

export async function proxyGraphQL(request: Request) {
  const origin = request.headers.get('origin');
  if (origin) {
    try {
      if (new URL(origin).host !== request.headers.get('host'))
        return new Response(null, { status: 403, headers: noStore });
    } catch {
      return new Response(null, { status: 403, headers: noStore });
    }
  }
  const headers = identityProxyHeaders(request);
  if (!headers) return new Response(null, { status: 401, headers: noStore });
  const token = process.env.PROJECT_CREATOR_TOKEN;
  if (!token)
    return Response.json(
      { errors: [{ message: 'configuration error' }] },
      { status: 503, headers: noStore },
    );
  headers.set('content-type', 'application/json');
  headers.set('authorization', `Bearer ${token}`);
  try {
    const text = await request.text();
    if (Buffer.byteLength(text) > 1048576)
      return new Response(null, { status: 413, headers: noStore });
    const response = await fetch(backendURL(), {
      method: 'POST',
      headers,
      body: text,
      cache: 'no-store',
      redirect: 'error',
      signal: AbortSignal.any([request.signal, AbortSignal.timeout(190000)]),
    });
    const responseHeaders = new Headers({ ...noStore, 'content-type': 'application/json' });
    if (
      response.status === 403 &&
      response.headers.get('x-project-creator-access-denied') === 'project'
    )
      responseHeaders.set('x-project-creator-access-denied', 'project');
    return new Response(await response.text(), {
      status: response.status,
      headers: responseHeaders,
    });
  } catch {
    return Response.json(
      { errors: [{ message: 'backend unavailable' }] },
      { status: 502, headers: noStore },
    );
  }
}

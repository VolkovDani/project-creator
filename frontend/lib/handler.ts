import { endpoints } from './registry.generated';
import { execute, failureStatus } from './upstream';

function sameOrigin(headers: Headers) {
  const origin = headers.get('origin');
  if (!origin || headers.get('sec-fetch-site') === 'cross-site') return false;
  try {
    const url = new URL(origin);
    const protocol = headers.get('x-forwarded-proto');
    return url.host === headers.get('host') && (!protocol || url.protocol === protocol + ':');
  } catch {
    return false;
  }
}

export function allowSubmission(headers: Headers) {
  if (!sameOrigin(headers)) return false;
  if (process.env.NEXT_PUBLIC_PROJECT_CREATOR_BFF_CSRF !== '1') return true;
  const token = headers.get('cookie')?.match(/(?:^|;\s*)XSRF-TOKEN=([^;]+)/)?.[1];
  return !!token && token === headers.get('x-xsrf-token');
}

export async function handleUI(request: Request, path: string) {
  const headers = { 'cache-control': 'private, no-store' };
  const reject = (status: number) => new Response(null, { status, headers });
  if (!allowSubmission(request.headers)) return reject(403);
  const document = endpoints.get(path);
  if (!document) return reject(404);
  if (request.headers.get('content-type')?.split(';')[0].trim() !== 'application/json')
    return reject(415);
  if (Number(request.headers.get('content-length')) > 1048576) return reject(413);
  let input: unknown;
  try {
    const body = await request.text();
    if (Buffer.byteLength(body) > 1048576) return reject(413);
    input = JSON.parse(body);
  } catch {
    return reject(400);
  }
  try {
    const { data, tags } = await execute(document, input, {
      signal: request.signal,
      source: request.headers,
    });
    return Response.json({ data, tags }, { headers });
  } catch (error) {
    return reject(failureStatus(error));
  }
}

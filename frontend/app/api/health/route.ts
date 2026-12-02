import { backendURL, noStore } from '../../../lib/backendProxy.ts';

export const dynamic = 'force-dynamic';

export async function GET(request: Request) {
  const token = process.env.PROJECT_CREATOR_TOKEN;
  if (!token) return new Response(null, { status: 503, headers: noStore });
  try {
    const response = await fetch(backendURL('/healthz'), {
      headers: { authorization: `Bearer ${token}` },
      cache: 'no-store',
      redirect: 'error',
      signal: AbortSignal.any([request.signal, AbortSignal.timeout(4000)]),
    });
    await response.body?.cancel().catch(() => {});
    return new Response(null, { status: response.status, headers: noStore });
  } catch {
    return new Response(null, { status: 502, headers: noStore });
  }
}

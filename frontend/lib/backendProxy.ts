import { timingSafeEqual } from 'node:crypto';

export const noStore = { 'cache-control': 'no-store' };

export function backendURL(pathname?: string) {
  const url = new URL(process.env.PROJECT_CREATOR_GRAPHQL_URL || 'http://127.0.0.1:8080/graphql');
  if (pathname) {
    url.pathname = pathname;
    url.search = '';
  }
  return url;
}

export function identityProxyHeaders(request: Request) {
  const headers = new Headers();
  const expected = process.env.PROJECT_CREATOR_IDENTITY_PROXY_TOKEN;
  if (expected === undefined) return headers;

  const credential = request.headers.get('x-project-creator-proxy-token');
  const user = request.headers.get('x-user-id');
  // Credentials are printable ASCII without commas, which HTTP can use to join duplicates.
  if (
    expected.length < 32 ||
    /[^!-~]|,/.test(expected) ||
    !credential ||
    !user ||
    !/^[A-Za-z0-9][A-Za-z0-9._@-]{0,127}$/.test(user)
  )
    return null;

  const supplied = Buffer.from(credential);
  const configured = Buffer.from(expected);
  if (supplied.length !== configured.length || !timingSafeEqual(supplied, configured)) return null;
  headers.set('x-user-id', user);
  return headers;
}

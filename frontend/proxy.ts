import { type NextRequest, NextResponse } from 'next/server';
import { gatewayHeaders } from './lib/gateway';

// Reject untrusted page requests before Next can start streaming HTML.
export function proxy(request: NextRequest) {
  if (request.nextUrl.pathname === '/api/health') return NextResponse.next();
  if (!gatewayHeaders(request.headers))
    return new NextResponse(null, {
      status: 401,
      headers: { 'cache-control': 'private, no-store' },
    });
  return NextResponse.next();
}
export const config = { matcher: ['/((?!_next/static|_next/image|favicon.ico).*)'] };

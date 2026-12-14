import { timingSafeEqual } from 'node:crypto';
import gateway from '../../contracts/gateway.json';

const loginPattern = new RegExp(gateway.loginPattern);

// All paths (server rendering, actions, UI requests and events) use this
// allowlist. Browser cookies and credentials never reach the private API.
export function gatewayHeaders(source?: Pick<Headers, 'get'>): Record<string, string> | null {
  const mode = process.env.PROJECT_CREATOR_AUTH_MODE || 'local';
  if (mode === 'local') return {};
  if (mode !== 'gateway' || !source) return null;
  const loginHeader = process.env.PROJECT_CREATOR_USER_ID_HEADER || gateway.userHeader;
  const secretHeader = process.env.PROJECT_CREATOR_GATEWAY_SECRET_HEADER || gateway.secretHeader;
  const secret = process.env.PROJECT_CREATOR_GATEWAY_SECRET;
  const login = source.get(loginHeader);
  if (!login || !loginPattern.test(login)) return null;
  const forwarded: Record<string, string> = { [loginHeader]: login };
  if (secret) {
    const provided = Buffer.from(source.get(secretHeader) || '');
    const expected = Buffer.from(secret);
    if (provided.length !== expected.length || !timingSafeEqual(provided, expected)) return null;
    forwarded[secretHeader] = secret;
  }
  return forwarded;
}

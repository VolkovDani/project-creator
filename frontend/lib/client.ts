import { TaggedCache } from './cache.ts';
import { publicPath } from './publicPath.ts';

let csrfBootstrap: Promise<void> | undefined;

function csrfCookie() {
  return document.cookie.match(/(?:^|;\s*)XSRF-TOKEN=([^;]+)/)?.[1];
}

async function bffCSRFToken() {
  const token = csrfCookie();
  if (token) return token;

  // Spring Security saves its CSRF cookie when rendering the BFF login page.
  csrfBootstrap ??= fetch('/login', { cache: 'no-store', redirect: 'manual' })
    .then(async (response) => {
      await response.body?.cancel();
    })
    .finally(() => {
      csrfBootstrap = undefined;
    });
  await csrfBootstrap;
  return csrfCookie();
}

export const clientCache = new TaggedCache();
let unauthorized = false;
let sessionEpoch = 0;
export function clientSessionVersion() {
  return sessionEpoch;
}
// Next can remount a cached RSC payload after a session reset. Only a fresh
// response may seed the new session. Weak keys do not retain discarded pages.
const snapshotSessions = new WeakMap<object, number>();
export function sessionSnapshot<T extends object>(initial: T | null | undefined) {
  if (!initial) return initial;
  if (!snapshotSessions.has(initial)) snapshotSessions.set(initial, sessionEpoch);
  return snapshotSessions.get(initial) === sessionEpoch ? initial : undefined;
}
export function clearClientSession() {
  sessionEpoch++;
  unauthorized = false;
  clientCache.reset();
}
export function rejectClientSession() {
  if (!unauthorized) {
    unauthorized = true;
    sessionEpoch++;
    clientCache.reset();
  }
}
function ensureSession(epoch: number) {
  if (epoch !== sessionEpoch) throw Error('session changed');
}
function fallbackTags(variables: unknown) {
  const v = variables as { id?: string; projectId?: string; input?: { projectId?: string } };
  const id = v.projectId || v.input?.projectId || v.id;
  return ['projects', ...(id ? [`project:${id}`, `project:${id}:requirements`] : [])];
}
type Reply<T> = { status: number; data?: T; tags?: string[] };
export type Endpoint<T, V> = {
  path: string;
  mutate?: (variables: V) => Promise<Reply<T>>;
};
export async function query<T, V>(
  endpoint: Endpoint<T, V>,
  variables: V,
  options?: {
    tags?: string[];
    version?: string;
    notify?: boolean;
    cache?: boolean;
    signal?: AbortSignal;
  },
): Promise<T> {
  const epoch = sessionEpoch;
  const mutation = endpoint.mutate;
  const submit = async (): Promise<Reply<T>> => {
    // Native actions cannot carry the BFF header or an AbortSignal.
    if (mutation && !options?.signal && process.env.NEXT_PUBLIC_PROJECT_CREATOR_BFF_CSRF !== '1') {
      return mutation(variables);
    }
    const headers: Record<string, string> = { 'content-type': 'application/json' };
    if (
      process.env.NEXT_PUBLIC_PROJECT_CREATOR_BFF_CSRF === '1' &&
      typeof globalThis.document !== 'undefined'
    ) {
      const token = await bffCSRFToken();
      ensureSession(epoch);
      if (token) headers['X-XSRF-TOKEN'] = token;
    }
    const response = await fetch(publicPath('/api/ui/' + endpoint.path), {
      method: 'POST',
      headers,
      body: JSON.stringify(variables),
      cache: 'no-store',
      signal: options?.signal,
    });
    if (!response.ok) return { status: response.status };
    const payload = await response.json();
    return { status: response.status, data: payload.data, tags: payload.tags };
  };
  const load = async () => {
    const response = await submit();
    ensureSession(epoch);
    if (response.status === 401 || response.status === 403) {
      rejectClientSession();
      throw Error('unauthorized');
    }
    if (response.status !== 200 || !response.data) throw Error('request failed');
    unauthorized = false;
    return { data: response.data, tags: options?.tags ?? response.tags ?? fallbackTags(variables) };
  };
  if (mutation) {
    const result = await load();
    ensureSession(epoch);
    if (options?.notify === false) clientCache.evict(result.tags);
    else clientCache.invalidate(result.tags);
    return result.data;
  }
  // A caller-owned cancellation signal must not abort another caller’s shared read.
  if (options?.cache === false || options?.signal) {
    const result = await load();
    ensureSession(epoch);
    return result.data;
  }
  const result = await clientCache.read(
    JSON.stringify([endpoint.path, variables, options?.version]),
    load,
  );
  ensureSession(epoch);
  return result;
}

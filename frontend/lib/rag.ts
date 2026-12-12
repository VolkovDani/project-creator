export function indexStatus(
  index: { version: number; status: string } | undefined,
  currentVersion: number,
): 'pending' | 'running' | 'ready' | 'failed' {
  if (!index || index.version !== currentVersion) return 'pending';
  return index.status === 'ready' || index.status === 'failed' || index.status === 'running'
    ? index.status
    : 'pending';
}
export function requirementAnchor(id: string) {
  return `#requirement-${encodeURIComponent(id)}`;
}

export type SourceMention = { version: number; start: number; end: number };

export function mentionFromParams(params: URLSearchParams): SourceMention | undefined {
  function integer(key: string) {
    const raw = params.get(key);
    if (!raw || !/^\d+$/.test(raw)) return undefined;
    const value = Number(raw);
    return Number.isSafeInteger(value) ? value : undefined;
  }
  const version = integer('version');
  const start = integer('start');
  const end = integer('end');
  if (!version || start === undefined || end === undefined || end <= start) return undefined;
  return { version, start, end };
}

export function mentionRange(
  revision: { version: number; text: string } | undefined,
  { version, start, end }: SourceMention,
) {
  if (revision?.version !== version || end > Array.from(revision.text).length) return undefined;
  return { start, end };
}

export function requirementURL(
  projectId: string,
  id: string,
  source?: { sourceVersion: number } & (
    | { start: number; end: number }
    | { start?: never; end?: never }
  ),
) {
  const version = source ? `&version=${source.sourceVersion}` : '';
  const range = source?.start !== undefined ? `&start=${source.start}&end=${source.end}` : '';
  return `/projects/${encodeURIComponent(projectId)}/requirements?requirement=${encodeURIComponent(id)}${version}${range}${requirementAnchor(id)}`;
}

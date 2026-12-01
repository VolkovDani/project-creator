'use client';
import { createContext, type ReactNode, useCallback, useContext, useMemo } from 'react';
import { query } from '../../../lib/client';
import { RequirementIdentifiersDocument } from '../../../lib/generated';
import { t } from '../../../lib/i18n';
import { batchRequirementIdentifiers } from '../../../lib/requirementIdentifierBatch';
import { useResource } from '../../../lib/useResource';
import { useLocale } from '../../components/LocaleProvider';

const Context = createContext<ReturnType<typeof batchRequirementIdentifiers> | null>(null);
const empty = new Map<string, string>();

export function RequirementIdentifiers({
  projectId,
  children,
}: {
  projectId: string;
  children: ReactNode;
}) {
  const load = useMemo(
    () =>
      batchRequirementIdentifiers(async (ids) => {
        const { requirementIdentifiers } = await query(
          RequirementIdentifiersDocument,
          { projectId, ids },
          { tags: [`project:${projectId}:requirements`] },
        );
        return requirementIdentifiers;
      }),
    [projectId],
  );
  return <Context.Provider value={load}>{children}</Context.Provider>;
}

export function useRequirementIdentifiers(projectId: string, ids: string[]) {
  const { locale } = useLocale();
  const load = useContext(Context);
  const key = JSON.stringify([...new Set(ids)].sort());
  const read = useCallback(
    async () => ({ key, labels: load ? await load(JSON.parse(key)) : empty }),
    [load, key],
  );
  const resource = useResource(read, [`project:${projectId}:requirements`]);
  const labels = resource.data?.key === key ? resource.data.labels : undefined;
  function displayId(id: string) {
    const identifier = labels?.get(id);
    if (identifier) return identifier;
    if (resource.error) return t(locale, 'requirements.identifierUnavailable');
    return labels ? id : '…';
  }
  return {
    displayId,
    labels,
    loading: !resource.error && (resource.loading || !labels),
    error: resource.error,
    retry: resource.reload,
  };
}

export function RequirementLabel({
  projectId,
  id,
  format,
  assignedOnly = false,
}: {
  projectId: string;
  id: string;
  format?: (label: string) => string;
  assignedOnly?: boolean;
}) {
  const { labels, displayId } = useRequirementIdentifiers(projectId, [id]);
  const identifier = labels?.get(id);
  if (assignedOnly && !identifier) return null;
  const label = displayId(id);
  return format ? format(label) : label;
}

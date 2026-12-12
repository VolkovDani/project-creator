'use client';
import { useCallback, useEffect, useRef, useState } from 'react';
import { query } from '../../../lib/client';
import { type Locale, t } from '../../../lib/i18n';
import {
  IndexRequirementDocument,
  RequirementConnectionDocument,
  RequirementIndexByIdsDocument,
} from '../../../lib/ui';
import { useInfinite } from '../../../lib/useInfinite';
import Group from '../../components/Group';
import { LoadMore } from '../../components/ListControls';
import ResourceState from '../../components/ResourceState';
import IndexGroups from './IndexGroups';

export default function InfiniteIndexing({
  projectId,
  locale,
}: {
  projectId: string;
  locale: Locale;
}) {
  const load = useCallback(
    async (after: string | null) => {
      const { requirementsConnection: connection } = await query(RequirementConnectionDocument, {
        projectId,
        first: 40,
        after,
      });
      const ids = connection.edges.map(({ node }) => node.id);
      const entries = ids.length
        ? (
            await query(RequirementIndexByIdsDocument, {
              projectId,
              requirementIds: ids,
            })
          ).requirementIndexByIds
        : [];
      const byId = new Map(entries.map((entry) => [entry.requirementId, entry]));
      return {
        ...connection,
        edges: connection.edges.map((edge) => ({
          ...edge,
          node: { ...edge.node, entry: byId.get(edge.node.id) },
        })),
      };
    },
    [projectId],
  );
  const infinite = useInfinite({
    identity: `indexing:${projectId}`,
    tags: [`project:${projectId}`, `project:${projectId}:requirements`],
    load,
  });
  const [busy, setBusy] = useState<string>();
  const [mutationError, setMutationError] = useState(false);
  const active = useRef(true);
  useEffect(() => {
    active.current = true;
    return () => {
      active.current = false;
    };
  }, []);
  const index = async (requirementId: string) => {
    setBusy(requirementId);
    setMutationError(false);
    try {
      await query(IndexRequirementDocument, { projectId, requirementId });
      await infinite.refresh();
    } catch {
      if (active.current) setMutationError(true);
    } finally {
      if (active.current) setBusy(undefined);
    }
  };
  const more = useCallback(() => {
    if (!infinite.loading && !infinite.error && infinite.hasNextPage && !busy)
      void infinite.loadMore().catch(() => {});
  }, [infinite.loading, infinite.error, infinite.hasNextPage, infinite.loadMore, busy]);
  return (
    <>
      <ResourceState
        locale={locale}
        loading={infinite.loading}
        error={infinite.error || mutationError}
        hasData={infinite.loaded}
        retry={() => {
          setMutationError(false);
          void infinite.retry().catch(() => {});
        }}
      />
      <Group
        icon="indexing"
        id={`${projectId}:indexing`}
        title={t(locale, 'ui.indexing')}
        badge={t(locale, 'list.loaded', {
          count: infinite.rows.length,
          total: infinite.totalCount,
        })}
      >
        {infinite.loaded && infinite.rows.length === 0 && <p>{t(locale, 'requirements.empty')}</p>}
        <IndexGroups
          projectId={projectId}
          locale={locale}
          rows={infinite.rows}
          busy={busy}
          index={index}
        />
        <LoadMore
          observe
          locale={locale}
          {...infinite}
          loading={infinite.loading || !!busy}
          loadMore={more}
        />
      </Group>
    </>
  );
}

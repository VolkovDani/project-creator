'use client';
import { Fragment, type ReactNode, useCallback } from 'react';
import type { Locale } from '../../../../lib/i18n';
import { useInfinite } from '../../../../lib/useInfinite';
import { LoadMore } from '../../../components/ListControls';
import ResourceState from '../../../components/ResourceState';
import { VirtualList } from '../../../components/VirtualList';

type ListOptions<T> = {
  identity: string;
  tags: string[];
  load: (
    after: string | null,
  ) => Promise<{ items: T[]; pageInfo: { endCursor?: string | null; hasNextPage: boolean } }>;
};
type ViewProps<T> = {
  locale: Locale;
  empty?: string;
  inline?: boolean;
  render: (item: T) => ReactNode;
  focusedId?: string;
  estimatedRowHeight?: number;
};

export function useGlossaryList<T extends { id: string }>({
  load,
  tags,
  identity,
}: ListOptions<T>) {
  const read = useCallback(
    async (after: string | null) => {
      const { items, pageInfo } = await load(after);
      return { edges: items.map((node) => ({ node, cursor: node.id })), pageInfo };
    },
    [load],
  );
  return { ...useInfinite({ identity, tags, load: read }), identity };
}

export function GlossaryListView<T extends { id: string }>({
  load,
  tags,
  identity,
  ...view
}: ListOptions<T> & ViewProps<T>) {
  const list = useGlossaryList({ load, tags, identity });
  return <GlossaryListRows list={list} {...view} />;
}

export function GlossaryListRows<T extends { id: string }>({
  list,
  locale,
  empty,
  inline,
  render,
  focusedId,
  estimatedRowHeight,
}: ViewProps<T> & {
  list: ReturnType<typeof useGlossaryList<T>>;
}) {
  const more = useCallback(() => {
    if (!list.loading && !list.error && list.hasNextPage) void list.loadMore().catch(() => {});
  }, [list.loading, list.error, list.hasNextPage, list.loadMore]);
  return (
    <>
      <ResourceState
        locale={locale}
        loading={list.loading}
        error={list.error}
        hasData={list.loaded}
        retry={() => void list.retry().catch(() => {})}
      />
      {empty && list.loaded && !list.rows.length && <p>{empty}</p>}
      {inline ? (
        list.rows.map((item) => <Fragment key={item.id}>{render(item)}</Fragment>)
      ) : (
        <VirtualList
          identity={list.identity}
          items={list.rows}
          keyOf={(item) => item.id}
          renderItem={render}
          onEndReached={more}
          focusedId={focusedId}
          estimatedRowHeight={estimatedRowHeight}
          restoreScroll={false}
        />
      )}
      <LoadMore observe={inline} locale={locale} {...list} loadMore={more} />
    </>
  );
}

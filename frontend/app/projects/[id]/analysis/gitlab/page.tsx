'use client';
import Link from 'next/link';
import { useCallback, useEffect, useRef, useState } from 'react';
import { query } from '../../../../../lib/client';
import { t } from '../../../../../lib/i18n';
import { GitLabReviewsDocument } from '../../../../../lib/ui';
import { useInfinite } from '../../../../../lib/useInfinite';
import { LoadMore } from '../../../../components/ListControls';
import ResourceState from '../../../../components/ResourceState';
import { useProject } from '../../ProjectShell';
import { casesTag } from '../../test-cases/testCaseResources';
import { CommentEditor } from './CommentEditor';
import { IssuePicker } from './IssuePicker';
import { ReviewCard, ReviewRow, RunControls } from './Review';
import styles from './review.module.css';
import { SourceSettings } from './SourceSettings';
import { gitLabTag, Icon, type Project, Search, useReviewPermissions, useSearch } from './shared';

export default function GitLabReviewsPage() {
  const { project, locale } = useProject();
  return <Workspace key={project.id} projectId={project.id} locale={locale} />;
}

type Screen = 'reviews' | 'sources' | 'picker' | 'comment';

function Workspace({ projectId, locale }: Project) {
  const { search, filter, value, setValue, setFilter, identity } = useSearch();
  const [filters, setFilters] = useState(false);
  const [selected, setSelected] = useState('');
  const [detail, setDetail] = useState(false);
  const [screen, setScreen] = useState<Screen>('reviews');
  const root = useRef<HTMLDivElement>(null);
  const panel = useRef<HTMLDivElement>(null);
  const load = useCallback(
    async (after: string | null) => {
      const {
        gitLabReviews: { items, pageInfo, ...summary },
      } = await query(
        GitLabReviewsDocument,
        { projectId, after, search, filter },
        { cache: false },
      );
      const rows = items.map((review) => ({ id: review.id, review }));
      // Even an empty page can report hidden issues. The same summary ID updates the controls in place.
      const nodes =
        after === null || summary.warning ? [{ id: 'run-summary', summary }, ...rows] : rows;
      return { edges: nodes.map((node) => ({ node, cursor: node.id })), pageInfo };
    },
    [projectId, search, filter],
  );
  const list = useInfinite({
    identity: JSON.stringify(['gitlab', projectId, identity]),
    tags: [
      'access',
      gitLabTag(projectId),
      casesTag(projectId),
      `project:${projectId}:requirements`,
    ],
    load,
  });
  const rows = list.error ? [] : list.rows;
  const data = rows.find((row) => 'summary' in row)?.summary;
  const reviews = rows.flatMap((row) => ('review' in row ? [row.review] : []));
  const chosen = reviews.find((item) => item.id === selected);
  const active = chosen ?? reviews[0];
  const { manage, connect } = useReviewPermissions(!!data?.admin);
  const showPicker = screen === 'picker' && manage && data?.configured;
  const showSources = screen === 'sources' && data && (connect || data.configured);
  const showComment = screen === 'comment' && manage && chosen?.verdict === 'collision';
  const home = !showPicker && !showSources && !showComment;
  useEffect(() => {
    // Permission changes or a discarded review must also discard its editor.
    if (home) setScreen('reviews');
    if (!chosen) setDetail(false);
  }, [home, chosen]);
  function close() {
    setScreen('reviews');
    requestAnimationFrame(() => root.current?.focus());
  }
  function select(id: string) {
    setSelected(id);
    setDetail(true);
    requestAnimationFrame(() => panel.current?.focus());
  }
  function back() {
    setDetail(false);
    requestAnimationFrame(() =>
      root.current?.querySelector<HTMLButtonElement>('button[aria-current="true"]')?.focus(),
    );
  }
  const props = { locale, projectId };
  return (
    <div className={styles.root} tabIndex={-1} ref={root}>
      {(list.loading || list.error) && (
        <ResourceState
          locale={locale}
          loading={list.loading}
          error={list.error}
          hasData={list.loaded && !list.error}
          retry={() => void list.retry().catch(() => {})}
        />
      )}
      <div hidden={!home}>
        <RunControls
          locale={locale}
          data={data}
          onRun={() => setScreen('picker')}
          onSources={() => setScreen('sources')}
        />
        {data?.configured !== false && (
          <div className={styles.workspace} data-detail={detail && !!chosen}>
            <div className={`${styles.sheet} ${styles.queue}`}>
              <div className={styles.tools}>
                <div className={styles.line}>
                  <Search value={value} setValue={setValue} label={t(locale, 'gitlab.search')} />
                  <button
                    type="button"
                    aria-expanded={filters}
                    aria-label={t(locale, 'gitlab.filter')}
                    title={t(locale, 'gitlab.filter')}
                    className={filter ? styles.prepare : undefined}
                    onClick={() => setFilters(!filters)}
                  >
                    <Icon name="filter" />
                  </button>
                </div>
                {filters && (
                  <select
                    aria-label={t(locale, 'gitlab.result')}
                    value={filter}
                    onChange={(event) => setFilter(event.target.value)}
                  >
                    <option value="">{t(locale, 'gitlab.allResults')}</option>
                    {['collision', 'proposal', 'compatible', 'insufficient', 'no_baseline'].map(
                      (status) => (
                        <option key={status} value={status}>
                          {t(locale, `gitlab.badge.${status}`)}
                        </option>
                      ),
                    )}
                  </select>
                )}
              </div>
              {reviews.map((review) => (
                <ReviewRow
                  key={review.id}
                  locale={locale}
                  review={review}
                  current={review.id === active?.id}
                  onSelect={() => select(review.id)}
                />
              ))}
              {data && !list.hasNextPage && !reviews.length && (
                <p className={styles.empty}>
                  {t(locale, search || filter ? 'gitlab.notFound' : 'gitlab.empty')}
                </p>
              )}
              {home && (
                <LoadMore
                  locale={locale}
                  hasNextPage={list.hasNextPage}
                  loading={list.loading}
                  error={list.error}
                  loadMore={() => void list.loadMore().catch(() => {})}
                  observe
                />
              )}
            </div>
            <div className={styles.detail} tabIndex={-1} ref={panel}>
              {active && data && (
                <>
                  <button type="button" className={styles.mobile} onClick={back}>
                    <Icon name="back" />
                    {t(locale, 'gitlab.backList')}
                  </button>
                  <ReviewCard
                    {...props}
                    key={active.id}
                    review={active}
                    admin={data.admin}
                    onComment={() => {
                      setSelected(active.id);
                      setScreen('comment');
                    }}
                  />
                </>
              )}
            </div>
          </div>
        )}
        <footer className={styles.footer}>
          <Link href={`/projects/${encodeURIComponent(projectId)}/analysis`}>
            {t(locale, 'externalProposals.back')}
          </Link>
          <p>{t(locale, 'gitlab.help')}</p>
        </footer>
      </div>
      {!home && data && (
        <div className={styles.subpage}>
          <button type="button" onClick={close}>
            <Icon name="back" />
            {t(locale, 'gitlab.back')}
          </button>
          {showSources && <SourceSettings {...props} data={data} />}
          {showPicker && (
            <IssuePicker
              {...props}
              key={JSON.stringify(data.sources)}
              data={data}
              onClose={close}
            />
          )}
          {showComment && chosen && (
            <CommentEditor
              {...props}
              key={JSON.stringify([chosen.id, chosen.commentUrl, chosen.commentText])}
              review={chosen}
              canPublish={data.canPublish}
              onClose={close}
            />
          )}
        </div>
      )}
    </div>
  );
}

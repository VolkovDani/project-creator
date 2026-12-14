'use client';
import { useCallback, useState } from 'react';
import { selectionMax } from '../../../../../../contracts/gitlab.json';
import { query } from '../../../../../lib/client';
import { t } from '../../../../../lib/i18n';
import { GitLabIssuesDocument, StartGitLabReviewDocument } from '../../../../../lib/ui';
import { useInfinite } from '../../../../../lib/useInfinite';
import { LoadMore } from '../../../../components/ListControls';
import ResourceState from '../../../../components/ResourceState';
import styles from './review.module.css';
import {
  AutoFocusTitle,
  gitLabTag,
  Icon,
  issueName,
  type Project,
  Search,
  Source,
  type Summary,
  useAction,
  useSearch,
} from './shared';

export function IssuePicker({
  locale,
  projectId,
  data,
  onClose,
}: Project & { data: Summary; onClose: () => void }) {
  const { busy, error, submit } = useAction(locale);
  const { value, setValue, search, filter: source, setFilter, identity } = useSearch();
  const [selected, setSelected] = useState<string[]>([]);
  const load = useCallback(
    async (after: string | null) => {
      const {
        gitLabIssues: { items, warning, pageInfo },
      } = await query(GitLabIssuesDocument, { projectId, search, source, after }, { cache: false });
      const rows = items.map((issue) => ({ id: issue.issue, issue }));
      const nodes = warning ? [{ id: 'warning', warning }, ...rows] : rows;
      return { edges: nodes.map((node) => ({ node, cursor: node.id })), pageInfo };
    },
    [projectId, search, source],
  );
  const list = useInfinite({
    identity: JSON.stringify(['gitlab-issues', projectId, identity]),
    tags: ['access', gitLabTag(projectId)],
    load,
  });
  const issues = list.rows.flatMap((row) => ('issue' in row ? [row.issue] : []));
  const warning = list.rows.find((row) => 'warning' in row)?.warning;
  const visible = new Set(issues.map(({ issue }) => issue));
  const all = issues.length > 0 && issues.every(({ issue }) => selected.includes(issue));
  const locked = busy || data.status === 'running';
  const exceeds = selected.length > selectionMax;
  function run(issues?: string[]) {
    if (locked || (issues && (!issues.length || exceeds))) return;
    void submit(
      async () =>
        (
          await query(
            StartGitLabReviewDocument,
            { projectId, issues: issues ?? [] },
            { tags: [gitLabTag(projectId)] },
          )
        ).startGitLabReview,
      onClose,
    );
  }
  return (
    <article className={styles.sheet}>
      <div className={styles.part}>
        <header className={styles.spread}>
          <AutoFocusTitle title={t(locale, 'gitlab.picker')} />
          <span className={styles.muted}>{t(locale, 'gitlab.readOnly')}</span>
        </header>
        <div className={styles.line}>
          <Search value={value} setValue={setValue} label={t(locale, 'gitlab.lookup')} />
          <select
            aria-label={t(locale, 'gitlab.scope')}
            value={source}
            onChange={(event) => setFilter(event.target.value)}
          >
            <option value="">{t(locale, 'gitlab.all')}</option>
            {data.bindings.map((binding) => (
              <option key={binding.source} value={binding.source}>
                {binding.name || binding.source}
              </option>
            ))}
          </select>
        </div>
        {(list.error || list.loading) && (
          <ResourceState
            locale={locale}
            loading={list.loading}
            error={list.error}
            hasData={list.loaded && !list.error}
            retry={() => void list.retry().catch(() => {})}
          />
        )}
        {!list.error && (
          <>
            {warning && <p role="alert">{t(locale, `gitlab.warning.${warning}`)}</p>}
            {issues.length > 0 && (
              <div className={styles.spread}>
                <label className={styles.checkbox}>
                  <input
                    type="checkbox"
                    checked={all}
                    disabled={locked || list.loading}
                    onChange={() =>
                      setSelected(
                        all
                          ? selected.filter((id) => !visible.has(id))
                          : [...new Set([...selected, ...visible])],
                      )
                    }
                  />
                  {t(locale, 'gitlab.selectVisible')}
                </label>
                <span className={styles.muted}>
                  {t(locale, 'gitlab.shown', { count: issues.length })}
                </span>
              </div>
            )}
            <div>
              {issues.map((issue) => (
                <div key={issue.issue} className={styles.item}>
                  <label className={styles.checkbox}>
                    <input
                      type="checkbox"
                      checked={selected.includes(issue.issue)}
                      disabled={locked}
                      onChange={(event) =>
                        setSelected(
                          event.target.checked
                            ? [...selected, issue.issue]
                            : selected.filter((id) => id !== issue.issue),
                        )
                      }
                    />
                    {issue.title}
                  </label>
                  <span className={`${styles.meta} ${styles.issueLink}`}>
                    <Source url={issue.url} label={`${issueName(issue)} · ${issue.issue}`} />
                  </span>
                </div>
              ))}
              <LoadMore
                locale={locale}
                hasNextPage={list.hasNextPage}
                loading={list.loading}
                error={list.error}
                loadMore={() => void list.loadMore().catch(() => {})}
                observe
              />
              {list.loaded && !issues.length && !list.hasNextPage && (
                <p>{t(locale, 'gitlab.notFound')}</p>
              )}
            </div>
          </>
        )}
        {error && <p role="alert">{error}</p>}
        {exceeds && <p role="alert">{t(locale, 'gitlab.selectionLimit', { max: selectionMax })}</p>}
      </div>
      <div className={`${styles.part} ${styles.spread}`}>
        <span className={styles.muted}>
          {t(locale, 'gitlab.selected', { count: selected.length })}
        </span>
        <div className={styles.line}>
          <button type="button" disabled={busy} onClick={onClose}>
            {t(locale, 'requirements.cancel')}
          </button>
          {!selected.length && !source && !value.trim() && (
            <button type="button" disabled={locked} onClick={() => run()}>
              {t(locale, 'gitlab.runAll')}
            </button>
          )}
          <button
            type="button"
            className="primary-action"
            disabled={locked || !selected.length || exceeds || list.error || list.loading}
            onClick={() => run(selected)}
          >
            <Icon name="run" />
            {t(locale, 'gitlab.runSelected')}
          </button>
        </div>
      </div>
    </article>
  );
}

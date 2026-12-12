'use client';
import Link from 'next/link';
import { useCallback, useId } from 'react';
import { query } from '../../../../../lib/client';
import { t } from '../../../../../lib/i18n';
import { GitLabReviewsDocument } from '../../../../../lib/ui';
import { useInfinite } from '../../../../../lib/useInfinite';
import { LoadMore } from '../../../../components/ListControls';
import ResourceState from '../../../../components/ResourceState';
import { useProject } from '../../ProjectShell';
import { casesTag } from '../../test-cases/testCaseResources';
import { gitLabTag, ReviewCard, RunControls } from './Review';

export default function GitLabReviewsPage() {
  const { project, locale } = useProject();
  const projectId = project.id;
  const tag = gitLabTag(projectId);
  // Each visit must recheck access to the GitLab sources, including when returning from another page.
  const visit = useId();
  const load = useCallback(
    async (after: string | null) => {
      const {
        gitLabReviews: { items, pageInfo, ...summary },
      } = await query(GitLabReviewsDocument, { projectId, after }, { cache: false });
      const rows = items.map((review) => ({ id: review.id, review }));
      // Even an empty page can report hidden issues. The same summary ID updates the controls in place.
      const nodes =
        after === null || summary.warning ? [{ id: 'run-summary', summary }, ...rows] : rows;
      return { edges: nodes.map((node) => ({ node, cursor: node.id })), pageInfo };
    },
    [projectId],
  );
  const list = useInfinite({
    identity: JSON.stringify(['gitlab', projectId, visit]),
    tags: [tag, casesTag(projectId), `project:${projectId}:requirements`],
    load,
  });
  return (
    <section aria-labelledby="gitlab-title">
      <h2 id="gitlab-title">{t(locale, 'gitlab.title')}</h2>
      <p>{t(locale, 'gitlab.help')}</p>
      <p>
        <Link href={`/projects/${encodeURIComponent(projectId)}/analysis`}>
          {t(locale, 'externalProposals.back')}
        </Link>
      </p>
      <ResourceState
        locale={locale}
        loading={list.loading}
        error={list.error}
        hasData={list.loaded && !list.error}
        retry={() => void list.retry().catch(() => {})}
      />
      {!list.error &&
        list.rows.map((row) =>
          'summary' in row ? (
            <RunControls key={row.id} projectId={projectId} locale={locale} data={row.summary} />
          ) : (
            <ReviewCard key={row.id} projectId={projectId} locale={locale} review={row.review} />
          ),
        )}
      {list.loaded && !list.hasNextPage && !list.error && list.rows.length === 1 && (
        <p>{t(locale, 'gitlab.empty')}</p>
      )}
      <LoadMore
        locale={locale}
        hasNextPage={list.hasNextPage}
        loading={list.loading}
        error={list.error}
        loadMore={() => void list.loadMore().catch(() => {})}
        observe
      />
    </section>
  );
}

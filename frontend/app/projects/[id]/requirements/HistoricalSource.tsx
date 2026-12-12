import Link from 'next/link';
import { type Ref, useCallback, useId } from 'react';
import { query } from '../../../../lib/client';
import { type Locale, t } from '../../../../lib/i18n';
import { mentionRange, requirementURL, type SourceMention } from '../../../../lib/rag';
import { RequirementRevisionHistoryDocument } from '../../../../lib/ui';
import { useResource } from '../../../../lib/useResource';
import ResourceState from '../../../components/ResourceState';
import { MatchedText } from '../MatchedText';

function revealMention(paragraph: HTMLParagraphElement | null) {
  paragraph?.querySelector('mark[data-candidate]')?.scrollIntoView({ block: 'nearest' });
}

export default function HistoricalSource({
  projectId,
  requirementId,
  currentVersion,
  mention,
  articleRef,
  locale,
}: {
  projectId: string;
  requirementId: string;
  currentVersion: number;
  mention: SourceMention;
  articleRef: Ref<HTMLElement>;
  locale: Locale;
}) {
  const heading = useId();
  const tag = `project:${projectId}:requirements`;
  const { version } = mention;
  const load = useCallback(async () => {
    const { requirementRevisionHistory } = await query(
      RequirementRevisionHistoryDocument,
      { projectId, requirementId, first: 1, beforeVersion: version + 1 },
      { tags: [tag] },
    );
    return requirementRevisionHistory[0];
  }, [projectId, requirementId, version, tag]);
  const { data, loading, error, reload } = useResource(load, [tag]);
  // History may skip a missing version. Never apply the range to a nearby revision.
  const highlight = error ? undefined : mentionRange(data, mention);
  return (
    <article
      className="card"
      id={`requirement-${requirementId}`}
      aria-labelledby={heading}
      tabIndex={-1}
      ref={articleRef}
    >
      <h3 id={heading}>{t(locale, 'requirements.sourceVersion', { version })}</h3>
      <p>
        <Link href={requirementURL(projectId, requirementId)}>
          {t(locale, 'requirements.openCurrentVersion', { version: currentVersion })}
        </Link>
      </p>
      <ResourceState
        locale={locale}
        loading={loading}
        error={error}
        hasData={!!highlight}
        retry={reload}
      />
      {data && highlight ? (
        <p className="user-content" ref={revealMention}>
          <MatchedText
            projectId={projectId}
            text={data.text}
            matches={[]}
            locale={locale}
            highlight={highlight}
          />
        </p>
      ) : (
        !loading && !error && <p role="status">{t(locale, 'requirements.sourceUnavailable')}</p>
      )}
    </article>
  );
}

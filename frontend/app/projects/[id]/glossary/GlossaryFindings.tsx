'use client';
import Link from 'next/link';
import { type ReactNode, useCallback, useId, useState } from 'react';
import { query } from '../../../../lib/client';
import { type Locale, t } from '../../../../lib/i18n';
import { requirementURL } from '../../../../lib/rag';
import {
  GlossaryCandidatePagesDocument,
  GlossaryOccurrencePagesDocument,
} from '../../../../lib/ui';
import { useCapabilities } from '../../../components/Access';
import type { Finding, Occurrence } from '../CandidateDefinition';
import type { GlossaryDraft } from '../GlossaryEditor';
import CandidateExcerpt from './CandidateExcerpt';
import GlossaryFormDecision from './GlossaryFormDecision';
import { GlossaryListView } from './GlossaryListView';
import styles from './glossary.module.css';

type Props = {
  projectId: string;
  locale: Locale;
  termId?: string;
  onDraft?: (draft: GlossaryDraft) => void;
};

function tags(projectId: string) {
  return [`project:${projectId}:glossary`, `project:${projectId}:requirements`];
}

export default function GlossaryFindings({ projectId, locale, termId, onDraft }: Props) {
  const { canEdit } = useCapabilities();
  const load = useCallback(
    async (after: string | null) =>
      (
        await query(
          GlossaryCandidatePagesDocument,
          { projectId, after, termId },
          { tags: tags(projectId) },
        )
      ).glossaryCandidatesConnection,
    [projectId, termId],
  );
  return (
    <GlossaryListView
      locale={locale}
      identity={JSON.stringify(['glossaryCandidates', projectId, termId])}
      tags={tags(projectId)}
      load={load}
      inline={!!termId}
      empty={t(locale, termId ? 'glossary.noForms' : 'glossary.noCandidates')}
      render={(item) => (
        <FindingCard
          projectId={projectId}
          locale={locale}
          item={item}
          onDraft={canEdit ? onDraft : undefined}
        />
      )}
    />
  );
}

function FindingCard({ projectId, locale, item, onDraft }: Props & { item: Finding }) {
  const targetId = useId();
  const spellingId = useId();
  const [expanded, setExpanded] = useState(false);
  const [first, ...others] = item.occurrences;
  const isForm = item.kind === 'form';
  const byOccurrence = isForm && item.rule === 'ambiguous';
  const label = item.name ? `${item.name} (${item.abbreviation})` : item.abbreviation;
  const draft = (candidate: Occurrence) =>
    onDraft?.({ name: item.name, variant: item.abbreviation, candidate });

  const excerptId = (source: Occurrence) => `${targetId}-source-${encodeURIComponent(source.id)}`;
  function renderSource(source: Occurrence) {
    const quoteId = excerptId(source);
    return (
      <div key={source.id} className={styles.occurrence}>
        <p id={quoteId} className="user-content">
          <CandidateExcerpt candidate={source} />
        </p>
        <div className={styles.source}>
          <Link
            aria-describedby={quoteId}
            href={requirementURL(projectId, source.sourceId, source)}
          >
            {t(locale, 'glossary.openMention')}
          </Link>
          <span className="muted">
            {t(locale, 'requirements.version', { version: source.sourceVersion })}
          </span>
          {!isForm && onDraft && source.id !== first.id && (
            <button type="button" aria-describedby={quoteId} onClick={() => draft(source)}>
              {t(locale, 'glossary.chooseOccurrence')}
            </button>
          )}
        </div>
        {byOccurrence && (
          <GlossaryFormDecision
            projectId={projectId}
            locale={locale}
            item={item}
            source={source}
            describedBy={`${targetId} ${quoteId}`}
          />
        )}
      </div>
    );
  }
  return (
    <article
      className={item.status === 'review' ? 'card' : styles.form}
      aria-labelledby={isForm ? `${spellingId} ${targetId}` : undefined}
    >
      <div className={styles.findingHeader}>
        {isForm ? (
          <>
            <strong id={spellingId}>{item.spelling}</strong>
            <span>{t(locale, `glossary.formStatus.${item.status}`)}</span>
          </>
        ) : onDraft && first ? (
          <button type="button" aria-describedby={excerptId(first)} onClick={() => draft(first)}>
            {label}
          </button>
        ) : (
          <strong>{label}</strong>
        )}
        <span className="muted">
          {t(locale, 'glossary.occurrenceCount', { count: item.occurrenceCount })}
        </span>
      </div>
      {isForm && (
        <>
          <div id={targetId}>{t(locale, 'glossary.formTarget', { name: item.name })}</div>
          <div className="muted">
            {t(locale, `glossary.formRule.${item.rule}`, { base: item.base })}
          </div>
        </>
      )}
      {first && renderSource(first)}
      {isForm && !byOccurrence && (
        <GlossaryFormDecision
          projectId={projectId}
          locale={locale}
          item={item}
          describedBy={`${spellingId} ${targetId}`}
        />
      )}
      {item.occurrenceCount > 1 && (
        <details onToggle={(event) => setExpanded(event.currentTarget.open)}>
          <summary>{t(locale, 'glossary.moreOccurrences')}</summary>
          {expanded && others.map(renderSource)}
          {expanded && item.pageInfo.hasNextPage && (
            <OccurrencePages
              projectId={projectId}
              locale={locale}
              item={item}
              render={renderSource}
            />
          )}
        </details>
      )}
    </article>
  );
}

function OccurrencePages({
  projectId,
  locale,
  item,
  render,
}: {
  projectId: string;
  locale: Locale;
  item: Finding;
  render: (source: Occurrence) => ReactNode;
}) {
  const load = useCallback(
    async (after: string | null) => {
      // The finding already contains the first page. Continue from its cursor.
      if (!after) return { items: [], pageInfo: item.pageInfo };
      return (
        await query(
          GlossaryOccurrencePagesDocument,
          { projectId, findingId: item.id, after },
          { tags: tags(projectId) },
        )
      ).glossaryOccurrences;
    },
    [projectId, item.id, item.pageInfo],
  );
  return (
    <GlossaryListView
      locale={locale}
      identity={JSON.stringify([
        'glossaryOccurrences',
        projectId,
        item.id,
        item.pageInfo.endCursor,
      ])}
      tags={tags(projectId)}
      load={load}
      inline
      render={render}
    />
  );
}

'use client';
import { useState } from 'react';
import { query } from '../../../../lib/client';
import { fieldErrorMessage, type Locale, t } from '../../../../lib/i18n';
import { ReviewGlossaryFormDocument } from '../../../../lib/ui';
import { useCapabilities } from '../../../components/Access';
import type { Finding, Occurrence } from '../CandidateDefinition';

type Action = 'accept' | 'exclude' | 'reset';

export default function GlossaryFormDecision({
  projectId,
  locale,
  item,
  source,
  describedBy,
}: {
  projectId: string;
  locale: Locale;
  item: Finding;
  source?: Occurrence;
  describedBy: string;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  if (!useCapabilities().canEdit) return null;
  const scope = source ? 'occurrence' : item.rule === 'suffix' ? 'role' : 'form';
  const reset = item.status === 'accepted' || item.status === 'excluded';

  async function review(action: Action) {
    setBusy(true);
    setError('');
    try {
      const result = await query(
        ReviewGlossaryFormDocument,
        {
          input: {
            projectId,
            findingId: item.id,
            termId: item.termId,
            termVersion: item.termVersion,
            action,
            ...(source && {
              sourceId: source.sourceId,
              sourceVersion: source.sourceVersion,
              start: source.start,
              end: source.end,
            }),
          },
        },
        { tags: [`project:${projectId}:glossary`, `project:${projectId}:requirements`] },
      );
      const { saved, fieldErrors } = result.reviewGlossaryForm;
      if (!saved)
        setError(
          fieldErrors.map((e) => fieldErrorMessage(locale, e)).join(' ') ||
            t(locale, 'app.submitError'),
        );
    } catch {
      setError(t(locale, 'app.submitError'));
    } finally {
      setBusy(false);
    }
  }

  function button(action: Action) {
    return (
      <button
        type="button"
        disabled={busy}
        aria-describedby={describedBy}
        onClick={() => void review(action)}
      >
        {t(locale, `glossary.${scope}.${action}`, { name: item.relatedName })}
      </button>
    );
  }
  return (
    <>
      {reset ? (
        button('reset')
      ) : (
        <>
          {button('accept')}
          {button('exclude')}
        </>
      )}
      {error && <p role="alert">{error}</p>}
    </>
  );
}

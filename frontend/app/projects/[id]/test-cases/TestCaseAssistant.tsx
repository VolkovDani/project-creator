'use client';
import Link from 'next/link';
import { type FormEvent, useState } from 'react';
import { query } from '../../../../lib/client';
import { type Locale, t } from '../../../../lib/i18n';
import {
  RequestTestCaseAssistanceDocument,
  type RequestTestCaseAssistanceMutation,
  type TestCaseAssistanceCitationFieldsFragment,
} from '../../../../lib/ui';
import { useCapabilities } from '../../../components/Access';
import { GroupSummary } from '../../../components/GroupSummary';
import { RequirementLabel } from '../RequirementIdentifiers';

type Assistance = RequestTestCaseAssistanceMutation['requestTestCaseAssistance'];
export type SuggestedCase = NonNullable<Assistance['draft']>;

interface Props {
  projectId: string;
  locale: Locale;
  caseId?: string;
  requirementId?: string;
  onUseDraft?: (draft: SuggestedCase) => void;
  citationHref: (citation: TestCaseAssistanceCitationFieldsFragment) => string;
}

export function TestCaseAssistant({
  projectId,
  locale,
  caseId,
  requirementId,
  onUseDraft,
  citationHref,
}: Props) {
  const [behavior, setBehavior] = useState('');
  const [result, setResult] = useState<Assistance>();
  const [busy, setBusy] = useState(false);
  const [requestFailed, setRequestFailed] = useState(false);
  if (!useCapabilities().canEdit) return null;
  const draft = result?.draft;
  const drafting = caseId === undefined;

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setBusy(true);
    setResult(undefined);
    setRequestFailed(false);
    try {
      const response = await query(
        RequestTestCaseAssistanceDocument,
        {
          input: {
            projectId,
            caseId,
            requirementId,
            mode: drafting ? 'DRAFT' : 'REVIEW',
            behavior: drafting ? behavior.trim() : undefined,
            locale,
          },
        },
        { notify: false },
      );
      setResult(response.requestTestCaseAssistance);
    } catch {
      setRequestFailed(true);
    } finally {
      setBusy(false);
    }
  }

  return (
    <details className="data-group">
      <GroupSummary icon="checklist">
        {t(locale, drafting ? 'testAssistant.draft' : 'testAssistant.review')}
      </GroupSummary>
      <form onSubmit={submit}>
        {drafting && (
          <label>
            {t(locale, 'testAssistant.behavior')}
            <textarea
              value={behavior}
              onChange={(event) => {
                setBehavior(event.currentTarget.value);
                setResult(undefined);
              }}
              disabled={busy}
              rows={3}
              maxLength={4000}
            />
          </label>
        )}
        <button type="submit" disabled={busy || (drafting && !requirementId && !behavior.trim())}>
          {t(locale, drafting ? 'testAssistant.generate' : 'testAssistant.runReview')}
        </button>
      </form>
      {busy && <p role="status">{t(locale, 'app.loading')}</p>}
      {requestFailed && <p role="alert">{t(locale, 'testAssistant.failed')}</p>}
      {result && result.status !== 'ready' && (
        <p role="alert">
          {t(locale, result.status === 'stale' ? 'testAssistant.stale' : 'testAssistant.failed')}
        </p>
      )}
      {draft && (
        <>
          <h4>{draft.title}</h4>
          <p>{[draft.role, draft.initialState, draft.preconditions].filter(Boolean).join(' · ')}</p>
          <ol>
            {draft.steps.map((step, index) => (
              <li key={JSON.stringify([index, step.action])}>
                <p>{step.action}</p>
                <p>{step.expectation}</p>
                {step.question && <p>{step.question}</p>}
                <Citations projectId={projectId} citations={step.citations} href={citationHref} />
              </li>
            ))}
          </ol>
          {onUseDraft && (
            <button type="button" onClick={() => onUseDraft(draft)}>
              {t(locale, 'testAssistant.useDraft')}
            </button>
          )}
        </>
      )}
      {result?.status === 'ready' && !draft && (
        <>
          {result.findings.length === 0 && <p>{t(locale, 'testAssistant.noFindings')}</p>}
          {result.findings.map((finding) => (
            <section key={JSON.stringify([finding.fieldId, finding.status, finding.fieldQuote])}>
              <h4>{findingLabel(locale, finding.status)}</h4>
              <p>
                {[finding.role, finding.state, finding.preconditions].filter(Boolean).join(' · ')}
              </p>
              <blockquote>{finding.fieldQuote}</blockquote>
              {finding.otherFieldQuote && <blockquote>{finding.otherFieldQuote}</blockquote>}
              {finding.reason && <p>{finding.reason}</p>}
              {finding.proposal && <p>{finding.proposal}</p>}
              {finding.questionKey === 'testAssistant.ownerCurrencyQuestion' ? (
                <p>{t(locale, finding.questionKey, { candidates: finding.questionDetails })}</p>
              ) : finding.questionKey === 'testAssistant.ownerEvidenceQuestion' ? (
                <p>{t(locale, finding.questionKey)}</p>
              ) : finding.question ? (
                <p>{finding.question}</p>
              ) : null}
              <Citations projectId={projectId} citations={finding.citations} href={citationHref} />
            </section>
          ))}
        </>
      )}
      {result?.provenance && (
        <p>
          {t(locale, 'testAssistant.provenance')} <code>{result.provenance}</code>
        </p>
      )}
    </details>
  );
}

function findingLabel(locale: Locale, status: string) {
  switch (status) {
    case 'supported':
      return t(locale, 'testAssistant.supported');
    case 'discrepancy':
      return t(locale, 'testAssistant.discrepancy');
    case 'missing_evidence':
      return t(locale, 'testAssistant.missingEvidence');
    case 'unknown_currency':
      return t(locale, 'testAssistant.unknownCurrency');
    default:
      return t(locale, 'testAssistant.conflictingEvidence');
  }
}

function Citations({
  projectId,
  citations,
  href,
}: {
  projectId: string;
  citations: TestCaseAssistanceCitationFieldsFragment[];
  href: Props['citationHref'];
}) {
  if (!citations.length) return null;
  return (
    <ul>
      {citations.map((cite) => (
        <li key={JSON.stringify([cite.requirementId, cite.version, cite.start, cite.end])}>
          <Link href={href(cite)}>{cite.quote}</Link>
          <RequirementLabel
            projectId={projectId}
            id={cite.requirementId}
            assignedOnly
            format={(id) => ` · ${id}`}
          />
        </li>
      ))}
    </ul>
  );
}

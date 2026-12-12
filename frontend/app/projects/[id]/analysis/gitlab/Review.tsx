'use client';
import Link from 'next/link';
import { useState } from 'react';
import requirement from '../../../../../../contracts/requirement.json';
import { query } from '../../../../../lib/client';
import { fieldErrorMessage, type Locale, t } from '../../../../../lib/i18n';
import { requirementURL } from '../../../../../lib/rag';
import { validateRequirement } from '../../../../../lib/requirementValidation';
import {
  DecideGitLabProposalDocument,
  type GitLabDecisionInput,
  type GitLabReviewsQuery,
  StartGitLabReviewDocument,
  type StartGitLabReviewMutation,
} from '../../../../../lib/ui';
import { useCapabilities } from '../../../../components/Access';
import { RequirementLabel } from '../../RequirementIdentifiers';
import { sourceHref } from '../../test-cases/testCaseResources';
import styles from './review.module.css';

type Page = GitLabReviewsQuery['gitLabReviews'];
export type Review = Page['items'][number];
type Project = { projectId: string; locale: Locale };
type Action = StartGitLabReviewMutation['startGitLabReview'];
export const gitLabTag = (projectId: string) => `project:${projectId}:gitlab`;

function useAction(locale: Locale) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  async function submit(action: () => Promise<Action>) {
    if (busy) return;
    setBusy(true);
    setError('');
    try {
      const result = await action();
      if (result.fieldErrors.length)
        setError(result.fieldErrors.map((e) => fieldErrorMessage(locale, e)).join(' '));
      else if (result.status !== 'ok' && result.status !== 'started')
        setError(t(locale, `gitlab.action.${result.status}`));
    } catch {
      setError(t(locale, 'gitlab.action.failed'));
    } finally {
      setBusy(false);
    }
  }
  return { busy, error, submit };
}

function timestamp(locale: Locale, value: string) {
  const date = new Date(value);
  return Number.isNaN(date.valueOf())
    ? value
    : date.toLocaleString(locale, { dateStyle: 'medium', timeStyle: 'short' });
}

export function RunControls({
  projectId,
  locale,
  data,
}: Project & { data: Omit<Page, 'items' | 'pageInfo'> }) {
  const { canEdit } = useCapabilities();
  const { busy, error, submit } = useAction(locale);
  const [issue, setIssue] = useState('');
  const { checked, failed, created } = data;
  const running = busy || data.status === 'running';
  async function start() {
    const { startGitLabReview } = await query(
      StartGitLabReviewDocument,
      { projectId, issue: issue.trim() || null },
      { tags: [gitLabTag(projectId)] },
    );
    return startGitLabReview;
  }
  return (
    <>
      <div className={styles.summary}>
        {data.configured && (
          <>
            <div>
              <strong>{t(locale, 'gitlab.sources')}</strong>
              {data.sources.join(', ')}
            </div>
            <div>
              <strong>{t(locale, 'gitlab.schedule')}</strong>
              {data.schedule || t(locale, 'gitlab.off')}
            </div>
          </>
        )}
        <div>
          <strong>{t(locale, 'gitlab.lastRun')}</strong>
          {t(locale, `gitlab.status.${data.status}`)}
          {data.lastRun && ` · ${timestamp(locale, data.lastRun)}`}
        </div>
      </div>
      {data.lastRun && <p>{t(locale, 'gitlab.counts', { checked, failed, created })}</p>}
      {data.warning && <p role="alert">{t(locale, `gitlab.warning.${data.warning}`)}</p>}
      {canEdit &&
        (data.configured ? (
          <form
            className={styles.run}
            onSubmit={(event) => {
              event.preventDefault();
              if (!running) void submit(start);
            }}
          >
            <label>
              {t(locale, 'gitlab.issue')}
              <input
                value={issue}
                onChange={(event) => setIssue(event.target.value)}
                disabled={running}
                placeholder={t(locale, 'gitlab.all')}
              />
            </label>
            <button type="submit" disabled={running}>
              {t(locale, 'gitlab.run')}
            </button>
          </form>
        ) : (
          <p>{t(locale, 'gitlab.disabled')}</p>
        ))}
      {error && <p role="alert">{error}</p>}
    </>
  );
}

function Source({ url, label }: { url: string; label: string }) {
  const target = URL.parse(url);
  if (
    !target ||
    !['https:', 'http:'].includes(target.protocol) ||
    target.username ||
    target.password
  )
    return label;
  return (
    <a href={target.href} target="_blank" rel="noopener noreferrer">
      {label}
    </a>
  );
}

function Evidence({ locale, source }: { locale: Locale; source: { url: string; quote: string } }) {
  return (
    <blockquote className={styles.quote}>
      <Source url={source.url} label={t(locale, 'gitlab.source')} />
      <div className="user-content">{source.quote}</div>
    </blockquote>
  );
}

type Decision = 'accept' | 'reject' | 'link';
export function decisionInput(
  identity: Pick<GitLabDecisionInput, 'projectId' | 'proposalId' | 'reviewId'>,
  decision: Decision,
  draft: { text: string; requirementId: string },
): GitLabDecisionInput {
  const input = { ...identity, decision };
  if (decision === 'accept')
    return { ...input, text: validateRequirement(requirement, draft.text).normalized };
  if (decision === 'link') return { ...input, requirementId: draft.requirementId.trim() };
  return input;
}

function Proposal({
  projectId,
  locale,
  reviewId,
  proposal,
}: Project & { reviewId: string; proposal: Review['proposals'][number] }) {
  const [text, setText] = useState(proposal.text);
  const [requirementId, setRequirementId] = useState(proposal.requirementId ?? '');
  const { canEdit } = useCapabilities();
  const { busy, error, submit } = useAction(locale);
  const [textError] = validateRequirement(requirement, text).errors;
  function decide(decision: Decision) {
    const input = decisionInput({ projectId, reviewId, proposalId: proposal.id }, decision, {
      text,
      requirementId,
    });
    const tags = [gitLabTag(projectId)];
    if (decision === 'accept') tags.push(`project:${projectId}:requirements`);
    void submit(
      async () =>
        (await query(DecideGitLabProposalDocument, { input }, { tags })).decideGitLabProposal,
    );
  }
  return (
    <div className={styles.proposal}>
      <h4>{t(locale, `gitlab.proposal.${proposal.status}`)}</h4>
      <Evidence locale={locale} source={proposal} />
      {proposal.question && <p className="user-content">{proposal.question}</p>}
      {canEdit && proposal.status === 'pending_review' ? (
        <>
          <label>
            {t(locale, 'gitlab.text')}
            <textarea
              value={text}
              aria-invalid={!!textError}
              disabled={busy}
              onChange={(event) => setText(event.target.value)}
            />
          </label>
          {textError && <p role="alert">{t(locale, textError.messageKey, textError.params)}</p>}
          <button
            type="button"
            className="primary-action"
            disabled={busy || !!textError}
            onClick={() => decide('accept')}
          >
            {t(locale, 'gitlab.accept')}
          </button>
          <button type="button" disabled={busy} onClick={() => decide('reject')}>
            {t(locale, 'gitlab.reject')}
          </button>
          <div className={styles.run}>
            <label>
              {t(locale, 'gitlab.id')}
              <input
                disabled={busy}
                value={requirementId}
                onChange={(event) => setRequirementId(event.target.value)}
              />
            </label>
            <button
              type="button"
              disabled={busy || !requirementId.trim()}
              onClick={() => decide('link')}
            >
              {t(locale, 'gitlab.link')}
            </button>
            <Link
              target="_blank"
              href={
                requirementId.trim()
                  ? requirementURL(projectId, requirementId.trim())
                  : `/projects/${encodeURIComponent(projectId)}/requirements`
              }
            >
              {t(locale, requirementId.trim() ? 'gitlab.open' : 'nav.requirements')}
            </Link>
          </div>
          {error && <p role="alert">{error}</p>}
        </>
      ) : (
        <>
          <p className="user-content">{proposal.text}</p>
          {(proposal.status === 'accepted' || proposal.status === 'linked') &&
            proposal.requirementId && (
              <Link href={requirementURL(projectId, proposal.requirementId)}>
                <RequirementLabel projectId={projectId} id={proposal.requirementId} />
              </Link>
            )}
        </>
      )}
    </div>
  );
}

export function ReviewCard({ projectId, locale, review }: Project & { review: Review }) {
  return (
    <article className="card">
      <h3>
        <Source url={review.url} label={review.issue} /> · {review.title}
      </h3>
      <div className={styles.dates}>
        {t(locale, 'gitlab.dates', {
          updated: timestamp(locale, review.updatedAt),
          checked: timestamp(locale, review.checkedAt),
        })}
      </div>
      <p>
        <strong className={review.verdict === 'collision' ? styles.collision : undefined}>
          {t(locale, `gitlab.verdict.${review.verdict}`)}
        </strong>
      </p>
      {review.question && <p className="user-content">{review.question}</p>}
      {review.conflicts.map((conflict) => (
        <div
          className={styles.conflict}
          key={JSON.stringify([
            conflict.requirementId,
            conflict.version,
            conflict.url,
            conflict.quote,
          ])}
        >
          <p className="user-content">{conflict.explanation}</p>
          <div className={styles.comparison}>
            <Evidence locale={locale} source={conflict} />
            <blockquote className={styles.quote}>
              <Link href={sourceHref(projectId, conflict)}>
                {conflict.identifier || conflict.requirementId} ·{' '}
                {t(locale, 'requirements.version', { version: conflict.version })}
              </Link>
              <div className="user-content">{conflict.requirementQuote}</div>
            </blockquote>
          </div>
        </div>
      ))}
      {review.proposals.map((proposal) => (
        <Proposal
          key={proposal.id}
          reviewId={review.id}
          proposal={proposal}
          projectId={projectId}
          locale={locale}
        />
      ))}
    </article>
  );
}

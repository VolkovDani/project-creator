'use client';
import Link from 'next/link';
import { useState } from 'react';
import requirement from '../../../../../../contracts/requirement.json';
import { query } from '../../../../../lib/client';
import { type Locale, t } from '../../../../../lib/i18n';
import { requirementURL } from '../../../../../lib/rag';
import { validateRequirement } from '../../../../../lib/requirementValidation';
import { DecideGitLabProposalDocument, type GitLabDecisionInput } from '../../../../../lib/ui';
import { RequirementLabel } from '../../RequirementIdentifiers';
import { sourceHref } from '../../test-cases/testCaseResources';
import styles from './review.module.css';
import {
  gitLabTag,
  Icon,
  issueName,
  type Project,
  type Review,
  Source,
  type Summary,
  timestamp,
  useAction,
  useReviewPermissions,
} from './shared';

export type { Review } from './shared';

export function RunControls({
  locale,
  data,
  onSources,
  onRun,
}: {
  locale: Locale;
  data?: Summary;
  onSources: () => void;
  onRun: () => void;
}) {
  const { manage, connect } = useReviewPermissions(!!data?.admin);
  return (
    <>
      <header className={styles.spread}>
        <div>
          <h2 id="gitlab-title">{t(locale, 'gitlab.title')}</h2>
          {data?.configured && (
            <div className={styles.meta}>
              <span>
                <Icon name="moon" />
                {data.schedule
                  ? t(locale, 'gitlab.daily', { time: data.schedule })
                  : t(locale, 'gitlab.off')}
              </span>
              {manage && (
                <span role="status">
                  {data.status === 'completed' && <Icon name="check" />}
                  {t(locale, `gitlab.status.${data.status}`)}
                  {data.lastRun && ` · ${timestamp(locale, data.lastRun)}`}
                </span>
              )}
              {manage && data.lastRun && (
                <span>
                  {t(locale, 'gitlab.counts', {
                    checked: data.checked,
                    failed: data.failed,
                    created: data.created,
                  })}
                </span>
              )}
            </div>
          )}
        </div>
        {data && (connect || data.configured) && (
          <div className={styles.actions}>
            <button type="button" onClick={onSources}>
              <Icon name="sources" />
              {t(locale, manage ? 'gitlab.settings' : 'gitlab.myAccess')}
            </button>
            {manage && data.configured && (
              <button
                type="button"
                className="primary-action"
                disabled={data.status === 'running'}
                onClick={onRun}
              >
                <Icon name="run" />
                {t(locale, 'gitlab.run')}
              </button>
            )}
          </div>
        )}
      </header>
      {data && !data.configured && (
        <p>
          {t(
            locale,
            connect ? 'gitlab.connectFirst' : manage ? 'gitlab.contactAdmin' : 'gitlab.disabled',
          )}
        </p>
      )}
      {data?.warning && <p role="alert">{t(locale, `gitlab.warning.${data.warning}`)}</p>}
    </>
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

type ProposalProps = Project & { reviewId: string; proposal: Review['proposals'][number] };

export function DecisionForm({
  projectId,
  locale,
  reviewId,
  proposal,
  decision,
  onCancel,
}: ProposalProps & { decision: Decision; onCancel: () => void }) {
  const [text, setText] = useState(proposal.text);
  const [requirementId, setRequirementId] = useState(proposal.requirementId ?? '');
  const { busy, error, submit } = useAction(locale);
  const [textError] = validateRequirement(requirement, text).errors;
  const invalid =
    (decision === 'accept' && !!textError) || (decision === 'link' && !requirementId.trim());
  function decide() {
    const input = decisionInput({ projectId, reviewId, proposalId: proposal.id }, decision, {
      text,
      requirementId,
    });
    const tags = [gitLabTag(projectId)];
    if (decision === 'accept') tags.push(`project:${projectId}:requirements`);
    void submit(
      async () =>
        (await query(DecideGitLabProposalDocument, { input }, { tags })).decideGitLabProposal,
      onCancel,
    );
  }
  return (
    <form
      className={styles.stack}
      onSubmit={(event) => {
        event.preventDefault();
        if (!invalid) decide();
      }}
    >
      {decision === 'accept' && (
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
        </>
      )}
      {decision === 'link' && (
        <>
          <label>
            {t(locale, 'gitlab.id')}
            <input
              disabled={busy}
              value={requirementId}
              onChange={(event) => setRequirementId(event.target.value)}
            />
          </label>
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
        </>
      )}
      {decision === 'reject' && <strong>{t(locale, 'gitlab.confirmReject')}</strong>}
      <div className={styles.line}>
        <button type="button" disabled={busy} onClick={onCancel}>
          {t(locale, 'requirements.cancel')}
        </button>
        <button type="submit" disabled={busy || invalid}>
          {t(locale, `gitlab.confirm.${decision}`)}
        </button>
      </div>
      {error && <p role="alert">{error}</p>}
    </form>
  );
}

function Proposal(props: ProposalProps & { canDecide: boolean }) {
  const { locale, projectId, proposal, canDecide } = props;
  const [decision, setDecision] = useState<Decision>();
  const pending = proposal.status === 'pending_review';
  return (
    <div className={styles.part}>
      <div className={styles.heading}>
        <h4 className={pending ? styles.proposal : styles.success}>
          <Icon name={pending ? 'proposal' : 'check'} />
          {t(locale, `gitlab.proposal.${proposal.status}`)}
        </h4>
        <details className={styles.evidence}>
          <summary>{t(locale, 'gitlab.quote')}</summary>
          <blockquote className={styles.quote}>
            <Source url={proposal.url} label={t(locale, 'gitlab.source')} />
            <div className="user-content">{proposal.quote}</div>
          </blockquote>
        </details>
      </div>
      {proposal.question && <p className="user-content">{proposal.question}</p>}
      {(!pending || !canDecide || decision !== 'accept') && (
        <p className="user-content">{proposal.text}</p>
      )}
      {pending && !canDecide && (
        <span className={styles.muted}>{t(locale, 'gitlab.access.read')}</span>
      )}
      {pending &&
        canDecide &&
        (decision ? (
          <DecisionForm {...props} decision={decision} onCancel={() => setDecision(undefined)} />
        ) : (
          <div className={styles.line}>
            <button type="button" className="primary-action" onClick={() => setDecision('accept')}>
              <Icon name="add" />
              {t(locale, 'gitlab.accept')}
            </button>
            <button type="button" onClick={() => setDecision('link')}>
              <Icon name="link" />
              {t(locale, 'gitlab.link')}
            </button>
            <button type="button" onClick={() => setDecision('reject')}>
              <Icon name="reject" />
              {t(locale, 'gitlab.reject')}
            </button>
          </div>
        ))}
      {(proposal.status === 'accepted' || proposal.status === 'linked') &&
        proposal.requirementId && (
          <Link href={requirementURL(projectId, proposal.requirementId)}>
            <RequirementLabel projectId={projectId} id={proposal.requirementId} />
          </Link>
        )}
    </div>
  );
}

export function ReviewRow({
  locale,
  review,
  current,
  onSelect,
}: {
  locale: Locale;
  review: Review;
  current: boolean;
  onSelect: () => void;
}) {
  const pending = review.proposals.some((p) => p.status === 'pending_review');
  return (
    <button type="button" className={styles.row} aria-current={current} onClick={onSelect}>
      <span className={styles.meta}>
        <b>#{review.issue.split('#').at(-1)}</b>
        {issueName(review)}
        {review.commentUrl && (
          <span title={t(locale, 'gitlab.comment.posted')}>
            <Icon name="comment" />
          </span>
        )}
      </span>
      <strong>{review.title}</strong>
      <span className={styles.meta}>
        {(review.verdict !== 'compatible' || !review.proposals.length) && (
          <span
            className={
              review.verdict === 'collision'
                ? styles.collision
                : review.verdict === 'compatible'
                  ? styles.success
                  : undefined
            }
          >
            <Icon
              name={
                review.verdict === 'compatible'
                  ? 'check'
                  : review.verdict === 'collision'
                    ? 'collision'
                    : 'issue'
              }
            />
            {t(locale, `gitlab.badge.${review.verdict}`)}
          </span>
        )}
        {review.proposals.length > 0 && (
          <span className={pending ? styles.proposal : styles.success}>
            <Icon name={pending ? 'proposal' : 'check'} />
            {t(locale, pending ? 'gitlab.badge.proposal' : 'gitlab.badge.resolved')}
          </span>
        )}
      </span>
    </button>
  );
}

export function ReviewCard({
  projectId,
  locale,
  review,
  admin,
  onComment,
}: Project & { review: Review; admin: boolean; onComment: () => void }) {
  const { manage, canEdit } = useReviewPermissions(admin);
  const canDecide = canEdit && review.canDecide;
  const collision = review.verdict === 'collision';
  const compatible = review.verdict === 'compatible';
  return (
    <article className={styles.sheet}>
      <header className={styles.part}>
        <div className={styles.spread}>
          <strong className={styles.issue}>
            <Icon name="issue" />
            <Source url={review.url} label={review.issue} />
          </strong>
          <span className={styles.muted}>
            {t(locale, 'gitlab.dates', {
              updated: timestamp(locale, review.updatedAt),
              checked: timestamp(locale, review.checkedAt),
            })}
          </span>
        </div>
        <h3>{review.title}</h3>
      </header>
      <div className={styles.part}>
        <h4 className={collision ? styles.collision : compatible ? styles.success : undefined}>
          <Icon name={collision ? 'collision' : compatible ? 'check' : 'issue'} />
          {t(locale, `gitlab.verdict.${review.verdict}`)}
        </h4>
        {review.question && <p className="user-content">{review.question}</p>}
        {review.conflicts.map((conflict) => (
          <div
            className={styles.stack}
            key={JSON.stringify([
              conflict.requirementId,
              conflict.version,
              conflict.url,
              conflict.quote,
            ])}
          >
            <p className="user-content">{conflict.explanation}</p>
            <div className={styles.comparison}>
              <blockquote className={styles.quote}>
                <Source url={conflict.url} label={t(locale, 'gitlab.source')} />
                <div className="user-content">{conflict.quote}</div>
              </blockquote>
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
        {(collision || review.commentUrl) && (
          <div className={styles.spread}>
            {collision &&
              (manage ? (
                <button className={styles.prepare} type="button" onClick={onComment}>
                  <Icon name="comment" />
                  {t(
                    locale,
                    review.commentUrl ? 'gitlab.comment.update' : 'gitlab.comment.prepare',
                  )}
                </button>
              ) : (
                <span className={styles.muted}>{t(locale, 'gitlab.comment.admin')}</span>
              ))}
            {review.commentUrl && (
              <Source url={review.commentUrl} label={t(locale, 'gitlab.comment.posted')} />
            )}
          </div>
        )}
      </div>
      {review.proposals.map((proposal) => (
        <Proposal
          key={JSON.stringify([proposal.id, canDecide])}
          reviewId={review.id}
          proposal={proposal}
          projectId={projectId}
          locale={locale}
          canDecide={canDecide}
        />
      ))}
    </article>
  );
}

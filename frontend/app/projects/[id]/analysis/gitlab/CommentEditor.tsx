'use client';
import { useState } from 'react';
import { commentMaxLength } from '../../../../../../contracts/gitlab.json';
import { query } from '../../../../../lib/client';
import { type Locale, t } from '../../../../../lib/i18n';
import { PublishGitLabCommentDocument } from '../../../../../lib/ui';
import styles from './review.module.css';
import {
  AutoFocusTitle,
  gitLabTag,
  Icon,
  type Project,
  type Review,
  Source,
  sourceURL,
  useAction,
} from './shared';

function initialDraft(locale: Locale, review: Review) {
  if (review.commentUrl) return review.commentText;
  // Only a verbatim title or description excerpt is public issue context. Skip
  // discussion links and text that could trigger Markdown, mentions or commands.
  const source = sourceURL(review.url);
  const quote =
    source &&
    !source.hash &&
    review.conflicts
      .find((c) => c.url === review.url && /^[\p{L}\p{N} .,!?…–—-]+$/u.test(c.quote))
      ?.quote.trim();
  if (quote) {
    const draft = t(locale, 'gitlab.comment.withQuote', { quote });
    if (Array.from(draft).length <= commentMaxLength) return draft;
  }
  return t(locale, 'gitlab.comment.default');
}

export function CommentEditor({
  projectId,
  locale,
  review,
  canPublish,
  onClose,
}: Project & { review: Review; canPublish: boolean; onClose: () => void }) {
  const updating = !!review.commentUrl;
  const [draft, setDraft] = useState(() => initialDraft(locale, review));
  const [preview, setPreview] = useState(false);
  const { busy, error, submit } = useAction(locale);
  const text = draft.trim();
  const tooLong = Array.from(text).length > commentMaxLength;
  const valid = !!text && !tooLong;
  function publish() {
    if (!valid || !preview || !canPublish || review.verdict !== 'collision') return;
    void submit(
      async () =>
        (
          await query(
            PublishGitLabCommentDocument,
            { projectId, reviewId: review.id, text, confirmed: true },
            { tags: [gitLabTag(projectId)] },
          )
        ).publishGitLabComment,
      onClose,
    );
  }
  return (
    <article className={styles.sheet}>
      <header className={styles.part}>
        <div className={styles.spread}>
          <strong>
            <Source url={review.url} label={review.issue} />
          </strong>
          <span className={styles.muted}>{sourceURL(review.url)?.host}</span>
        </div>
        <AutoFocusTitle title={review.title} />
      </header>
      <div className={styles.part}>
        <div className={styles.spread}>
          <h3>
            {t(
              locale,
              preview
                ? 'gitlab.comment.previewHeading'
                : updating
                  ? 'gitlab.comment.update'
                  : 'gitlab.comment.draft',
            )}
          </h3>
          <span className={styles.muted}>
            <Icon name="preview" />
            {t(locale, 'gitlab.comment.audience')}
          </span>
        </div>
        {updating && (
          <blockquote className={styles.quote}>
            <Source url={review.commentUrl} label={t(locale, 'gitlab.comment.posted')} />
            <div className="user-content">{review.commentText}</div>
          </blockquote>
        )}
        {preview ? (
          <p className={`user-content ${styles.quote}`}>{text}</p>
        ) : (
          <label>
            {t(locale, 'gitlab.comment.label')}
            <textarea
              rows={5}
              value={draft}
              aria-invalid={tooLong}
              onChange={(event) => setDraft(event.target.value)}
            />
          </label>
        )}
        {tooLong && (
          <p role="alert">{t(locale, 'validation.maxLength', { max: commentMaxLength })}</p>
        )}
        <p className={styles.muted}>
          {t(locale, updating ? 'gitlab.comment.replace' : 'gitlab.comment.scope')}
        </p>
        {!canPublish && <p role="status">{t(locale, 'gitlab.comment.unavailable')}</p>}
        {error && <p role="alert">{error}</p>}
      </div>
      <div className={`${styles.part} ${styles.spread}`}>
        <button
          type="button"
          disabled={busy}
          onClick={() => (preview ? setPreview(false) : onClose())}
        >
          {t(locale, preview ? 'gitlab.comment.edit' : 'requirements.cancel')}
        </button>
        {preview ? (
          canPublish && (
            <button
              type="button"
              className="primary-action"
              disabled={busy || !valid}
              onClick={publish}
            >
              {t(locale, updating ? 'gitlab.comment.sendUpdate' : 'gitlab.comment.send')}
            </button>
          )
        ) : (
          <button
            type="button"
            className="primary-action"
            disabled={!valid}
            onClick={() => setPreview(true)}
          >
            <Icon name="preview" />
            {t(locale, 'gitlab.comment.preview')}
          </button>
        )}
      </div>
    </article>
  );
}

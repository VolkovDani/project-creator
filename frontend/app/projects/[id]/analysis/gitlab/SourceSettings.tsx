'use client';
import { useState } from 'react';
import { query } from '../../../../../lib/client';
import { t } from '../../../../../lib/i18n';
import {
  ChangeGitLabSourceDocument,
  type ChangeGitLabSourceMutationVariables,
} from '../../../../../lib/ui';
import ConfirmationDialog from '../../../../components/ConfirmationDialog';
import styles from './review.module.css';
import {
  AutoFocusTitle,
  gitLabTag,
  Icon,
  type Project,
  Source,
  type Summary,
  sourceURL,
  useAction,
  useReviewPermissions,
} from './shared';

export function SourceSettings({ locale, projectId, data }: Project & { data: Summary }) {
  const { bindings, users, schedule, reviewUsers } = data;
  const { manage: admin, connect } = useReviewPermissions(data.admin);
  const [access, setAccess] = useState(false);
  const [selected, setSelected] = useState('');
  const [input, setInput] = useState('');
  const [remove, setRemove] = useState('');
  const [notice, setNotice] = useState('');
  const { busy, error, submit } = useAction(locale);
  const user = users.includes(selected) ? selected : users[0];
  const permissions = admin && !!user && access;
  const removing = bindings.find((b) => b.source === remove);
  const host = bindings.map((b) => sourceURL(b.url)?.host).find(Boolean);
  function change(params: Omit<ChangeGitLabSourceMutationVariables, 'projectId'>) {
    if (!admin || (params.action === 'add' && !connect)) return;
    setNotice('');
    void submit(
      async () =>
        (
          await query(
            ChangeGitLabSourceDocument,
            { projectId, ...params },
            { tags: [gitLabTag(projectId)] },
          )
        ).changeGitLabSource,
      () => {
        if (params.action === 'add') setInput('');
        setRemove('');
        setNotice(t(locale, `gitlab.changed.${params.action}`));
      },
    );
  }
  return (
    <article className={styles.sheet}>
      <div className={styles.part}>
        <header className={styles.spread}>
          <AutoFocusTitle title={t(locale, admin ? 'gitlab.sourcesTitle' : 'gitlab.myAccess')} />
          <span className={styles.muted}>{host}</span>
        </header>
        {admin && user && (
          <div className={styles.tabs}>
            <button type="button" aria-pressed={!permissions} onClick={() => setAccess(false)}>
              {t(locale, 'gitlab.sources')}
            </button>
            <button type="button" aria-pressed={permissions} onClick={() => setAccess(true)}>
              {t(locale, 'gitlab.access')}
            </button>
          </div>
        )}
        {permissions ? (
          <label className={styles.spread}>
            {t(locale, 'gitlab.user')}
            <select
              value={user}
              disabled={busy}
              onChange={(event) => {
                setSelected(event.target.value);
                setNotice('');
              }}
            >
              {users.map((name) => (
                <option key={name}>{name}</option>
              ))}
            </select>
          </label>
        ) : (
          <div className={`${styles.quote} ${styles.spread}`}>
            <strong className={styles.line}>
              <Icon name="moon" />
              {schedule ? t(locale, 'gitlab.daily', { time: schedule }) : t(locale, 'gitlab.off')}
            </strong>
            <span className={styles.muted}>{t(locale, 'gitlab.readOnly')}</span>
          </div>
        )}
        {(permissions || !admin) && (
          <span className={styles.muted}>{t(locale, 'gitlab.comment.admin')}</span>
        )}
        <div>
          {bindings.map((binding) => {
            const { source, name, url, grants } = binding;
            const label = name || source;
            return (
              <div key={source} className={`${styles.item} ${styles.spread}`}>
                <div>
                  <strong>
                    <Source url={url} label={label} />
                  </strong>
                  <div className={styles.muted}>
                    {t(locale, source.startsWith('epic:') ? 'gitlab.epic' : 'gitlab.project')} ·{' '}
                    {source}
                  </div>
                </div>
                {permissions ? (
                  <select
                    aria-label={t(locale, 'gitlab.grant', { source: label, user })}
                    disabled={busy}
                    value={grants.find((g) => g.user === user)?.access ?? 'none'}
                    onChange={(event) =>
                      change({ source, action: 'grant', user, access: event.target.value })
                    }
                  >
                    {(reviewUsers.includes(user)
                      ? ['none', 'read', 'review']
                      : ['none', 'read']
                    ).map((right) => (
                      <option key={right} value={right}>
                        {t(locale, `gitlab.access.${right}`)}
                      </option>
                    ))}
                  </select>
                ) : admin ? (
                  <div className={styles.line}>
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => change({ source, action: 'test' })}
                    >
                      {t(locale, 'gitlab.test')}
                    </button>
                    <button
                      type="button"
                      className="destructive-action"
                      disabled={busy}
                      aria-label={t(locale, 'gitlab.disconnect', { source: label })}
                      title={t(locale, 'gitlab.disconnect', { source: label })}
                      onClick={() => setRemove(source)}
                    >
                      <Icon name="trash" />
                    </button>
                  </div>
                ) : (
                  <span>{t(locale, `gitlab.access.${binding.access}`)}</span>
                )}
              </div>
            );
          })}
          {!bindings.length && (
            <p className={styles.muted}>
              {t(locale, connect ? 'gitlab.connectFirst' : 'gitlab.contactAdmin')}
            </p>
          )}
        </div>
        {connect && !permissions && (
          <form
            className={styles.stack}
            onSubmit={(event) => {
              event.preventDefault();
              if (input.trim()) change({ action: 'add', source: input.trim() });
            }}
          >
            <label>
              {t(locale, 'gitlab.add')}
              <input
                value={input}
                placeholder={t(locale, 'gitlab.example')}
                disabled={busy}
                onChange={(event) => setInput(event.target.value)}
              />
            </label>
            <div>
              <button type="submit" disabled={busy || !input.trim()}>
                <Icon name="add" />
                {t(locale, 'gitlab.connect')}
              </button>
            </div>
          </form>
        )}
        {notice && (
          <span className={styles.success} role="status">
            {notice}
          </span>
        )}
        {error && !removing && <p role="alert">{error}</p>}
        {admin && removing && (
          <ConfirmationDialog
            title={t(locale, 'gitlab.disconnect', { source: removing.name || removing.source })}
            locale={locale}
            destructive
            busy={busy}
            onCancel={() => setRemove('')}
            onConfirm={() => change({ source: remove, action: 'remove' })}
            confirmLabel={t(locale, 'gitlab.remove')}
          >
            <p>{t(locale, 'gitlab.removeWarning')}</p>
            {error && <p role="alert">{error}</p>}
          </ConfirmationDialog>
        )}
      </div>
    </article>
  );
}

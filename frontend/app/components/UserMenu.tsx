'use client';
import Link from 'next/link';
import { useContext, useEffect, useId, useRef, useState } from 'react';
import { type Access, capabilities, type ProjectScope } from '../../lib/access';
import { query } from '../../lib/client';
import { type Locale, t } from '../../lib/i18n';
import { publicPath } from '../../lib/publicPath';
import { LeaveProjectDocument } from '../../lib/ui';
import { AccessContext } from './Access';
import ConfirmationDialog from './ConfirmationDialog';
import { DesignIcon } from './DesignIcon';
import { InterfacePreferences, useLocale } from './LocaleProvider';
import styles from './UserMenu.module.css';

function Avatar({ login }: { login: string }) {
  const initials = login
    .split(/[.\s_-]+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((part) => Array.from(part)[0])
    .join('')
    .toUpperCase();
  return (
    <span aria-hidden="true" className={styles.avatar}>
      {initials}
    </span>
  );
}
export function Role({
  role,
  systemAdmin,
  locale,
}: {
  role: string;
  systemAdmin: boolean;
  locale: Locale;
}) {
  return (
    <span className={styles.role}>
      {t(locale, systemAdmin ? 'access.full' : `access.${role || 'none'}`)}
    </span>
  );
}
export function Profile({
  locale,
  access,
  project,
  onLeave,
}: {
  locale: Locale;
  access: Access;
  project?: ProjectScope;
  onLeave: () => void;
}) {
  const { canCreateProjects, systemAdmin } = capabilities(access, project);
  return (
    <>
      <div className={styles.head}>
        <Avatar login={access.login} />
        <div>
          <strong>{access.login}</strong>
          {systemAdmin && (
            <div className={styles.admin}>
              <DesignIcon name="technical" />
              {t(locale, 'access.systemAdmin')}
            </div>
          )}
        </div>
      </div>
      <div className={styles.group} aria-live="polite">
        <div className={styles.caption}>{t(locale, 'access.rights')}</div>
        {project && (
          <div className={styles.line}>
            <DesignIcon name="classification" />
            {t(locale, 'access.role')}
            <Role locale={locale} role={project.role} systemAdmin={systemAdmin} />
          </div>
        )}
        <div className={styles.line}>
          <DesignIcon name="projects" />
          {t(locale, 'access.creation')}
          <span className={canCreateProjects ? styles.allowed : 'muted'}>
            {canCreateProjects && <span aria-hidden="true">✓ </span>}
            {t(locale, canCreateProjects ? 'access.allowed' : 'access.denied')}
          </span>
        </div>
      </div>
      <div className={styles.group}>
        <div className={styles.caption}>{t(locale, 'access.settings')}</div>
        <InterfacePreferences />
      </div>
      {(systemAdmin || project?.role) && (
        <div className={styles.group}>
          {systemAdmin && <Link href="/administration">{t(locale, 'access.administration')}</Link>}
          {project?.role && (
            <button type="button" className="destructive-action" onClick={onLeave}>
              {t(locale, 'access.leave')}
            </button>
          )}
        </div>
      )}
    </>
  );
}
export function UserMenu() {
  const scope = useContext(AccessContext);
  const { locale } = useLocale();
  const id = useId();
  const trigger = useRef<HTMLButtonElement>(null);
  const root = useRef<HTMLDivElement>(null);
  const [open, setOpen] = useState(false);
  const [leaving, setLeaving] = useState(false);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState('');
  useEffect(() => {
    if (!open) return;
    function dismiss(event: Event) {
      if (event.target instanceof Node && !root.current?.contains(event.target)) setOpen(false);
    }
    function closeOnEscape(event: KeyboardEvent) {
      if (event.key !== 'Escape') return;
      event.preventDefault();
      setOpen(false);
      trigger.current?.focus();
    }
    document.addEventListener('keydown', closeOnEscape, true);
    document.addEventListener('pointerdown', dismiss);
    document.addEventListener('focusin', dismiss);
    return () => {
      document.removeEventListener('keydown', closeOnEscape, true);
      document.removeEventListener('pointerdown', dismiss);
      document.removeEventListener('focusin', dismiss);
    };
  }, [open]);
  if (!scope?.access.gateway) return <InterfacePreferences />;
  const { access, project } = scope;
  async function leave() {
    if (!project || busy) return;
    setBusy(true);
    try {
      const { leaveProject } = await query(LeaveProjectDocument, {
        projectId: project.id,
        revision: access.revision,
      });
      if (leaveProject.status === 'ok') {
        window.location.replace(publicPath('/'));
        return;
      }
      setFailure(leaveProject.status);
    } catch {
      setFailure('failed');
    } finally {
      setBusy(false);
    }
  }
  return (
    <div ref={root} className={styles.root}>
      <button
        type="button"
        ref={trigger}
        className={styles.trigger}
        aria-label={t(locale, 'access.menu', { login: access.login })}
        aria-expanded={open}
        aria-controls={id}
        onClick={() => setOpen(!open)}
      >
        <Avatar login={access.login} />
        <span className={styles.login}>{access.login}</span>
        <DesignIcon name="next" />
      </button>
      <section
        id={id}
        aria-label={t(locale, 'access.profile')}
        className={styles.menu}
        hidden={!open}
      >
        <Profile
          {...scope}
          locale={locale}
          onLeave={() => {
            setFailure('');
            setOpen(false);
            trigger.current?.focus();
            setLeaving(true);
          }}
        />
      </section>
      {leaving && project?.role && (
        <ConfirmationDialog
          locale={locale}
          title={t(locale, 'access.leave')}
          confirmLabel={t(locale, 'access.leave')}
          destructive
          busy={busy}
          onCancel={() => setLeaving(false)}
          onConfirm={() => void leave()}
        >
          <p>{t(locale, 'access.leaveHelp', { name: project.name })}</p>
          {failure && (
            <p className="error" role="alert">
              {t(locale, `access.${failure}`)}
            </p>
          )}
        </ConfirmationDialog>
      )}
    </div>
  );
}

export function NoAccess({ login, locale }: { login: string; locale: Locale }) {
  const [status, setStatus] = useState('');
  async function copy() {
    try {
      await navigator.clipboard.writeText(login);
      setStatus('copied');
    } catch {
      setStatus('copyError');
    }
  }
  return (
    <div>
      <h2>{t(locale, 'access.noProjects')}</h2>
      <p>{t(locale, 'access.request')}</p>
      <code>{login}</code>{' '}
      <button type="button" onClick={() => void copy()}>
        {t(locale, 'access.copy')}
      </button>
      <p role="status">{status && t(locale, `access.${status}`)}</p>
    </div>
  );
}

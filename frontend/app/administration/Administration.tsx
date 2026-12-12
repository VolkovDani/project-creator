'use client';
import Link from 'next/link';
import { useParams } from 'next/navigation';
import { useCallback, useState } from 'react';
import { query } from '../../lib/client';
import { type Locale, t } from '../../lib/i18n';
import {
  AccessMatrixDocument,
  type AccessMatrixQuery,
  ChangeProjectRolesDocument,
  type ProjectRoleChangeInput,
  SetProjectCreationDocument,
} from '../../lib/ui';
import { useResource } from '../../lib/useResource';
import { useCapabilities } from '../components/Access';
import { DesignIcon } from '../components/DesignIcon';
import LegacyProjectWarning from '../components/LegacyProjectWarning';
import { useLocale } from '../components/LocaleProvider';
import ResourceState from '../components/ResourceState';
import AccessAudit from './AccessAudit';
import styles from './Administration.module.css';
import { RoleEditor, SystemAdmins } from './RoleEditor';

export type Matrix = AccessMatrixQuery['accessMatrix'];
const globalTools = ['users', 'matrix', 'bulk', 'audit'];
const projectTools = ['members', 'audit'];
function home(projectId?: string) {
  return projectId
    ? `/projects/${encodeURIComponent(projectId)}/technical/administration`
    : '/administration';
}
function titleKey(tool: string, projectId?: string) {
  return projectId && tool === 'audit' ? 'access.projectAudit' : `access.${tool}`;
}
export function AdministrationCards({
  locale,
  systemAdmin,
  projectId,
}: {
  locale: Locale;
  systemAdmin: boolean;
  projectId?: string;
}) {
  function card(tool: string, id?: string) {
    const key = titleKey(tool, id);
    return (
      <Link key={key} className="card" href={`${home(id)}/${tool}`}>
        <strong className={styles.row}>
          <DesignIcon name="technical" />
          {t(locale, key)}
          <DesignIcon name="next" />
        </strong>
        <p>{t(locale, `${key}Help`)}</p>
      </Link>
    );
  }
  return (
    <div className="overview-links">
      {projectId && projectTools.map((tool) => card(tool, projectId))}
      {systemAdmin && globalTools.map((tool) => card(tool))}
    </div>
  );
}
export default function Administration({ projectId }: { projectId?: string }) {
  const { locale } = useLocale();
  const { systemAdmin, gateway, canManage } = useCapabilities();
  const { view = [] } = useParams<{ view?: string[] }>();
  const tool = view[0];
  const tools = projectId ? projectTools : globalTools;
  if (
    !gateway ||
    !(projectId ? canManage : systemAdmin) ||
    view.length > 1 ||
    (tool && !tools.includes(tool))
  )
    return <p>{t(locale, 'access.forbidden')}</p>;
  if (!tool)
    return (
      <>
        {projectId && <h2>{t(locale, 'access.administration')}</h2>}
        {systemAdmin && <LegacyProjectWarning locale={locale} />}
        <AdministrationCards locale={locale} systemAdmin={systemAdmin} projectId={projectId} />
      </>
    );
  const key = titleKey(tool, projectId);
  return (
    <section>
      <Link href={home(projectId)}>{t(locale, 'access.administration')}</Link>
      <h2>{t(locale, key)}</h2>
      <p>{t(locale, `${key}Help`)}</p>
      {tool === 'audit' ? (
        <AccessAudit projectId={projectId} locale={locale} />
      ) : (
        <Permissions key={tool} projectId={projectId} tool={tool} locale={locale} />
      )}
    </section>
  );
}
const accessTags = ['access', 'directory', 'projects'];
function Permissions({
  projectId,
  tool,
  locale,
}: {
  projectId?: string;
  tool: string;
  locale: Locale;
}) {
  const load = useCallback(
    async () =>
      (await query(AccessMatrixDocument, { projectId }, { tags: accessTags })).accessMatrix,
    [projectId],
  );
  const { data, loading, error, reload } = useResource(load, accessTags);
  const [busy, setBusy] = useState(false);
  const [status, setStatus] = useState('');
  async function save(
    change: { login: string; allowed: boolean } | { changes: ProjectRoleChangeInput[] },
  ) {
    if (!data || busy) return;
    setBusy(true);
    setStatus('');
    try {
      const revision = data.revision;
      const result =
        'changes' in change
          ? (await query(ChangeProjectRolesDocument, { revision, ...change })).changeProjectRoles
          : (await query(SetProjectCreationDocument, { revision, ...change })).setProjectCreation;
      setStatus(result.status === 'ok' ? 'saved' : result.status);
      if (result.status === 'stale' || result.status === 'ok') await reload();
    } catch {
      setStatus('failed');
    } finally {
      setBusy(false);
    }
  }
  return (
    <>
      <ResourceState
        locale={locale}
        loading={loading}
        error={error}
        hasData={!!data}
        retry={() => void reload()}
      />
      {status && (
        <p className={status === 'saved' ? '' : 'error'} role="status">
          {t(locale, `access.${status}`)}
        </p>
      )}
      {data &&
        !error &&
        (tool === 'users' ? (
          <Directory
            matrix={data}
            locale={locale}
            onChange={(login, allowed) => void save({ login, allowed })}
            busy={busy || loading}
          />
        ) : (
          <RoleEditor
            key={data.revision}
            mode={tool}
            matrix={data}
            locale={locale}
            onSave={(changes) => void save({ changes })}
            busy={busy || loading}
          />
        ))}
    </>
  );
}
function Directory({
  matrix,
  locale,
  onChange,
  busy,
}: {
  matrix: Matrix;
  locale: Locale;
  onChange: (login: string, allowed: boolean) => void;
  busy: boolean;
}) {
  const [filter, setFilter] = useState('');
  const users = matrix.users.filter(
    (user) =>
      !matrix.systemAdmins.includes(user.login) && user.login.includes(filter.trim().toLowerCase()),
  );
  return (
    <>
      <label>
        {t(locale, 'access.userFilter')}
        <input type="search" value={filter} onChange={(event) => setFilter(event.target.value)} />
      </label>
      <div className={styles.scroll}>
        <table>
          <thead>
            <tr>
              <th>{t(locale, 'access.login')}</th>
              <th>{t(locale, 'access.creation')}</th>
              <th>{t(locale, 'access.actions')}</th>
            </tr>
          </thead>
          <tbody>
            {users.map(({ login, canCreateProjects }) => (
              <tr key={login}>
                <th scope="row">{login}</th>
                <td>{t(locale, canCreateProjects ? 'access.allowed' : 'access.denied')}</td>
                <td>
                  <button
                    type="button"
                    className={canCreateProjects ? 'destructive-action' : undefined}
                    disabled={busy}
                    onClick={() => onChange(login, !canCreateProjects)}
                  >
                    {t(locale, canCreateProjects ? 'access.revoke' : 'access.grant')}
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
        {!users.length && <p>{t(locale, 'access.noMatches')}</p>}
      </div>
      <SystemAdmins matrix={matrix} locale={locale} />
    </>
  );
}

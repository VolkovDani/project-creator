'use client';
import { type ReactNode, useState } from 'react';
import {
  type Change,
  previewChanges,
  reviseChange,
  roles,
  selectedChanges,
} from '../../lib/access';
import { type Locale, t } from '../../lib/i18n';
import type { ProjectRoleChangeInput } from '../../lib/ui';
import { GroupSummary } from '../components/GroupSummary';
import type { Matrix } from './Administration';
import styles from './Administration.module.css';

type Projects = Matrix['projects'];
type Assignment = ProjectRoleChangeInput;
function cell({ login, projectId }: Pick<Assignment, 'login' | 'projectId'>) {
  return JSON.stringify([projectId, login]);
}
function projectLabel(locale: Locale, project: Projects[number]) {
  return project.archived ? `${project.name} · ${t(locale, 'access.archive')}` : project.name;
}
function roleTitle(locale: Locale, role: string) {
  return t(locale, `access.${role || 'none'}`);
}
function SelectRole({
  locale,
  value,
  label,
  onChange,
}: {
  locale: Locale;
  value: string;
  label: string;
  onChange: (role: string) => void;
}) {
  return (
    <select value={value} aria-label={label} onChange={(event) => onChange(event.target.value)}>
      {roles.map((role) => (
        <option key={role} value={role}>
          {roleTitle(locale, role)}
        </option>
      ))}
    </select>
  );
}
export function SystemAdmins({
  matrix,
  locale,
  children,
}: {
  matrix: Matrix;
  locale: Locale;
  children?: ReactNode;
}) {
  if (!matrix.systemAdmins.length) return null;
  return (
    <details className="data-group">
      <GroupSummary icon="projects" badge={matrix.systemAdmins.length}>
        {t(locale, 'access.global')}
      </GroupSummary>
      <p>{t(locale, 'access.systemHelp')}</p>
      <ul>
        {matrix.systemAdmins.map((login) => (
          <li key={login}>{login}</li>
        ))}
      </ul>
      {children}
    </details>
  );
}
function CheckList({
  title,
  options,
  selected,
  onChange,
  locale,
  extra,
}: {
  extra?: (id: string, name: string) => ReactNode;
  title: string;
  options: { id: string; name: string }[];
  selected: string[];
  onChange: (ids: string[]) => void;
  locale: Locale;
}) {
  return (
    <fieldset>
      <legend>
        {title} · {t(locale, 'access.selection', { count: selected.length })}
      </legend>
      <button
        type="button"
        disabled={!options.length}
        onClick={() => onChange([...new Set([...selected, ...options.map((item) => item.id)])])}
      >
        {t(locale, 'access.chooseAll')}
      </button>
      <button type="button" disabled={!selected.length} onClick={() => onChange([])}>
        {t(locale, 'access.clear')}
      </button>
      <div>
        {options.map(({ id, name }) => (
          <div key={id}>
            <label>
              <input
                type="checkbox"
                checked={selected.includes(id)}
                onChange={(event) =>
                  onChange(
                    event.target.checked
                      ? [...selected, id]
                      : selected.filter((value) => value !== id),
                  )
                }
              />
              {name}
            </label>
            {extra?.(id, name)}
          </div>
        ))}
        {!options.length && <p>{t(locale, 'access.noMatches')}</p>}
      </div>
    </fieldset>
  );
}

export function RoleEditor({
  matrix,
  mode,
  locale,
  busy,
  onSave,
}: {
  matrix: Matrix;
  mode: string;
  locale: Locale;
  busy: boolean;
  onSave: (changes: Assignment[]) => void;
}) {
  const bulk = mode === 'bulk';
  const [userFilter, setUserFilter] = useState('');
  const [projectFilter, setProjectFilter] = useState('');
  const [withoutAdmins, setWithoutAdmins] = useState(false);
  const [logins, setLogins] = useState<string[]>([]);
  const [ids, setIds] = useState<string[]>([]);
  const [targets, setTargets] = useState(new Map<string, string>());
  const [draft, setDraft] = useState(new Map<string, Assignment>());
  const [preview, setPreview] = useState<Change[]>();
  const users = matrix.users
    .map((u) => u.login)
    .filter((login) => login.toLowerCase().includes(userFilter.toLowerCase().trim()));
  const projects = matrix.projects.filter(
    (p) =>
      (!withoutAdmins || !p.members.some((m) => m.role === 'admin')) &&
      p.name.toLowerCase().includes(projectFilter.toLowerCase().trim()),
  );
  const current = new Map(
    matrix.projects.flatMap((p) =>
      p.members.map(({ login, role }) => [cell({ projectId: p.projectId, login }), role] as const),
    ),
  );
  function assignment(projectId: string, login: string, role: string) {
    return { projectId, login, role, previousRole: current.get(cell({ projectId, login })) ?? '' };
  }
  function edit(change: Assignment) {
    const next = new Map(draft);
    next.set(cell(change), change);
    setDraft(next);
  }
  function review() {
    const requested = bulk
      ? ids.flatMap((id) =>
          logins.map((login) => assignment(id, login, targets.get(id) ?? 'viewer')),
        )
      : [...draft.values()];
    setPreview(previewChanges(requested));
  }
  if (preview) {
    const selected = selectedChanges(preview);
    return (
      <>
        <h3>{t(locale, 'access.review')}</h3>
        <p>{t(locale, 'access.reviewHelp')}</p>
        <ChangePreview
          rows={preview}
          projects={matrix.projects}
          locale={locale}
          onChange={setPreview}
        />
        <button type="button" disabled={busy} onClick={() => setPreview(undefined)}>
          {t(locale, 'access.back')}
        </button>
        <button
          type="button"
          className="primary-action"
          disabled={busy || !selected.length}
          onClick={() => onSave(selected)}
        >
          {t(locale, 'access.save', { count: selected.length })}
        </button>
      </>
    );
  }
  function userRows(rows: string[]) {
    if (!bulk && (!rows.length || !projects.length)) return <p>{t(locale, 'access.noMatches')}</p>;
    if (bulk)
      return (
        <CheckList
          title={t(locale, 'access.users')}
          locale={locale}
          options={rows.map((login) => ({ id: login, name: login }))}
          selected={logins}
          onChange={setLogins}
        />
      );
    return (
      <div className={styles.scroll}>
        <table>
          <thead>
            <tr>
              <th>{t(locale, 'access.login')}</th>
              {projects.map((p) => (
                <th key={p.projectId} scope="col">
                  {projectLabel(locale, p)}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.map((login) => (
              <tr key={login}>
                <th scope="row">{login}</th>
                {projects.map((p) => {
                  const key = cell({ projectId: p.projectId, login });
                  return (
                    <td
                      key={p.projectId}
                      data-changed={
                        draft.has(key) && draft.get(key)?.role !== draft.get(key)?.previousRole
                      }
                    >
                      <SelectRole
                        locale={locale}
                        label={`${login} · ${projectLabel(locale, p)}`}
                        value={draft.get(key)?.role ?? current.get(key) ?? ''}
                        onChange={(role) => edit(assignment(p.projectId, login, role))}
                      />
                    </td>
                  );
                })}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    );
  }
  const admins = users.filter((login) => matrix.systemAdmins.includes(login));
  return (
    <>
      {mode !== 'members' && <MissingAdmins locale={locale} projects={matrix.projects} />}
      <div className={styles.filters}>
        <label>
          {t(locale, 'access.userFilter')}
          <input
            type="search"
            value={userFilter}
            onChange={(event) => setUserFilter(event.target.value)}
          />
        </label>
        {mode !== 'members' && (
          <>
            <label>
              {t(locale, 'access.projectFilter')}
              <input
                type="search"
                value={projectFilter}
                onChange={(event) => setProjectFilter(event.target.value)}
              />
            </label>
            <label>
              <input
                type="checkbox"
                checked={withoutAdmins}
                onChange={(event) => setWithoutAdmins(event.target.checked)}
              />
              {t(locale, 'access.withoutAdmins')}
            </label>
          </>
        )}
      </div>
      <div className={bulk ? styles.choices : undefined}>
        {mode === 'members' ? (
          <>
            <h3>{t(locale, 'access.explicit')}</h3>
            {userRows(
              users.filter((login) => matrix.projects[0]?.members.some((m) => m.login === login)),
            )}
            <h3>{t(locale, 'access.users')}</h3>
            {userRows(
              users.filter((login) => !matrix.projects[0]?.members.some((m) => m.login === login)),
            )}
          </>
        ) : (
          userRows(users.filter((login) => !matrix.systemAdmins.includes(login)))
        )}
        {bulk && (
          <CheckList
            locale={locale}
            title={t(locale, 'app.title')}
            options={projects.map((p) => ({ id: p.projectId, name: projectLabel(locale, p) }))}
            selected={ids}
            onChange={setIds}
            extra={(id, name) => (
              <SelectRole
                locale={locale}
                value={targets.get(id) ?? 'viewer'}
                label={`${t(locale, 'access.target')} · ${name}`}
                onChange={(role) => setTargets(new Map(targets).set(id, role))}
              />
            )}
          />
        )}
      </div>
      <SystemAdmins matrix={matrix} locale={locale}>
        {mode !== 'members' && admins.length > 0 && userRows(admins)}
      </SystemAdmins>
      <button
        className="primary-action"
        type="button"
        disabled={busy || (bulk ? !logins.length || !ids.length : !draft.size)}
        onClick={review}
      >
        {t(locale, 'access.review')}
      </button>
    </>
  );
}

export function ChangePreview({
  rows,
  projects,
  locale,
  onChange,
}: {
  rows: Change[];
  projects: Projects;
  locale: Locale;
  onChange: (rows: Change[]) => void;
}) {
  function update(index: number, row: Change) {
    onChange(rows.with(index, row));
  }
  if (!rows.length) return <p>{t(locale, 'access.unchanged')}</p>;
  const names = new Map(projects.map((p) => [p.projectId, projectLabel(locale, p)]));
  return (
    <div className={styles.scroll}>
      <table>
        <thead>
          <tr>
            {[
              'access.login',
              'ui.project',
              'access.previous',
              'access.target',
              'access.include',
            ].map((key) => (
              <th key={key}>{t(locale, key)}</th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((row, index) => {
            const name = names.get(String(row.projectId)) ?? row.projectId;
            const label = `${row.login} · ${name}`;
            return (
              <tr key={cell(row)}>
                <th scope="row">{row.login}</th>
                <td>{name}</td>
                <td>{roleTitle(locale, row.previousRole)}</td>
                <td>
                  <SelectRole
                    locale={locale}
                    label={label}
                    value={row.role}
                    onChange={(role) => update(index, reviseChange(row, role))}
                  />
                  <strong
                    className={
                      roles.indexOf(row.role) < roles.indexOf(row.previousRole)
                        ? styles.warning
                        : styles.outcome
                    }
                  >
                    {t(locale, changeLabel(row))}
                  </strong>
                </td>
                <td>
                  <input
                    aria-label={`${t(locale, 'access.include')} · ${label}`}
                    type="checkbox"
                    checked={row.selected}
                    disabled={row.previousRole === row.role}
                    onChange={(event) => update(index, { ...row, selected: event.target.checked })}
                  />
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

function changeLabel(row: Change) {
  if (row.previousRole === row.role) return 'access.unchanged';
  if (!row.previousRole) return 'access.newMember';
  if (!row.role) return 'access.removed';
  return roles.indexOf(row.role) < roles.indexOf(row.previousRole)
    ? 'access.lower'
    : 'access.raised';
}
export function MissingAdmins({ locale, projects }: { locale: Locale; projects: Projects }) {
  const count = projects.filter((p) => !p.members.some((m) => m.role === 'admin')).length;
  return count > 0 ? (
    <p className={styles.warning}>{t(locale, 'access.missing', { count })}</p>
  ) : null;
}

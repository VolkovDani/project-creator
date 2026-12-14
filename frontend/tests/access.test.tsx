import assert from 'node:assert/strict';
import test from 'node:test';
import { renderToStaticMarkup } from 'react-dom/server';
import english from '../../contracts/i18n/en.json' with { type: 'json' };
import russian from '../../contracts/i18n/ru.json' with { type: 'json' };
import { auditValue } from '../app/administration/AccessAudit.tsx';
import { AdministrationCards } from '../app/administration/Administration.tsx';
import { ChangePreview, RoleEditor } from '../app/administration/RoleEditor.tsx';
import { AccessContext } from '../app/components/Access.tsx';
import { NoAccess, Profile } from '../app/components/UserMenu.tsx';
import Home from '../app/Home.tsx';
import { ReviewCard, RunControls } from '../app/projects/[id]/analysis/gitlab/Review.tsx';
import { DecisionCard } from '../app/projects/[id]/classification/ClassificationCard.tsx';
import { ArchiveNotice, ProjectActions } from '../app/projects/[id]/ProjectActions.tsx';
import TokenLimitsPage from '../app/projects/[id]/technical/token-limits/page.tsx';
import { capabilities, previewChanges, reviseChange, selectedChanges } from '../lib/access.ts';
import { clientCache } from '../lib/client.ts';
import { t } from '../lib/i18n.ts';
import { loadProjectDetail, loadProjectList } from '../lib/useProjects.ts';

const user = {
  login: 'alex.one',
  gateway: true,
  systemAdmin: false,
  canCreateProjects: false,
  revision: '2',
};
const project = { id: 'p', name: 'Demo', role: 'editor', archived: false };
test('gateway capabilities distinguish content, project, system, and archive permissions', () => {
  const viewer = capabilities(user, { ...project, role: 'viewer' });
  assert.ok(
    !viewer.canCreateProjects &&
      !viewer.canEdit &&
      !viewer.canManage &&
      !viewer.canIndex &&
      !viewer.canSetLimits,
  );
  const editor = capabilities({ ...user, canCreateProjects: true }, project);
  assert.ok(
    editor.canCreateProjects &&
      editor.canEdit &&
      !editor.canManage &&
      !editor.canIndex &&
      !editor.canSetLimits,
  );
  const admin = capabilities(user, { ...project, role: 'admin' });
  assert.ok(admin.canEdit && admin.canManage && admin.canIndex && !admin.canSetLimits);
  const system = capabilities({ ...user, systemAdmin: true }, { ...project, role: '' });
  assert.ok(system.canEdit && system.canManage && system.canSetLimits && system.canCreateProjects);
  const archived = capabilities({ ...user, systemAdmin: true }, { ...project, archived: true });
  assert.ok(
    archived.canManage && !archived.canEdit && !archived.canIndex && !archived.canSetLimits,
  );
  const local = capabilities({ ...user, gateway: false }, { ...project, role: '' });
  assert.ok(
    local.canCreateProjects &&
      local.canEdit &&
      local.canManage &&
      local.canIndex &&
      local.canSetLimits,
  );
});

test('both role editors show unchanged roles, require opt-in for downgrades and submit only checked corrections', () => {
  const changes = ['admin', 'editor', 'viewer', ''].map((previousRole, index) => ({
    projectId: 'p',
    login: String(index),
    previousRole,
    role: 'editor',
  }));
  const preview = previewChanges(changes);
  assert.deepEqual(
    preview.map((row) => row.selected),
    [false, false, true, true],
  );
  assert.deepEqual(selectedChanges(preview), [changes[2], changes[3]]);
  const corrected = [
    { ...preview[0], selected: true },
    reviseChange(preview[2], ''),
    reviseChange(preview[3], 'admin'),
  ];
  assert.deepEqual(selectedChanges(corrected), [changes[0], { ...changes[3], role: 'admin' }]);
  assert.deepEqual(selectedChanges([reviseChange(preview[1], 'viewer')]), []);
});
test('profile shows effective rights, personal membership and preferences, no project actions outside a project', () => {
  const render = (systemAdmin: boolean, scope?: typeof project) =>
    renderToStaticMarkup(
      <Profile locale="en" access={{ ...user, systemAdmin }} project={scope} onLeave={() => {}} />,
    );
  const outside = render(false);
  assert.match(outside, /alex\.one/);
  assert.match(outside, /Not allowed/);
  assert.doesNotMatch(outside, /Project role|Leave project|System administrator|Administration/);
  const inside = render(false, project);
  for (const key of ['access.editor', 'access.leave'])
    assert.ok(inside.includes(t('en', key)), key);
  assert.match(inside, /class="interface-preferences"/);
  const system = render(true, { ...project, role: '' });
  assert.match(system, /Full access/);
  assert.match(system, /System administrator/);
  assert.match(system, /href="\/administration"/);
  assert.doesNotMatch(system, /Leave project/);
  const empty = renderToStaticMarkup(<NoAccess login={user.login} locale="en" />);
  assert.match(empty, /alex\.one/);
  assert.match(empty, /Copy login/);
});
test('access dictionaries have matching keys and parameters', () => {
  const keys = (dict: Record<string, string>) =>
    Object.keys(dict)
      .filter((key) => key.startsWith('access.'))
      .sort();
  const en: Record<string, string> = english,
    ru: Record<string, string> = russian;
  assert.ok(keys(en).length);
  assert.deepEqual(keys(en), keys(ru));
  for (const key of keys(en))
    assert.deepEqual(en[key].match(/\{\w+\}/g)?.sort(), ru[key].match(/\{\w+\}/g)?.sort(), key);
});

test('project list renders role, archive and gateway menu, without unauthorized create links', () => {
  const initial = {
    totalCount: 1,
    edges: [{ cursor: 'one', node: { ...project, goal: 'A goal' } }],
    pageInfo: { endCursor: null, hasNextPage: false },
  };
  const render = (gateway: boolean) =>
    renderToStaticMarkup(<Home initial={initial} access={{ ...user, gateway }} />);
  const html = render(true);
  assert.ok(html.includes('alex.one') && html.includes('Редактор') && html.includes('Архив'));
  assert.doesNotMatch(html, /projects\/new/);
  const local = render(false);
  assert.match(local, /projects\/new/);
  assert.doesNotMatch(local, /alex.one|Редактор/);
});

const matrix = {
  revision: '2',
  users: [
    { login: 'alex', canCreateProjects: false },
    { login: 'olga', canCreateProjects: true },
  ],
  systemAdmins: ['root'],
  projects: [
    { projectId: '1', name: 'Alpha', archived: false, members: [{ login: 'olga', role: 'admin' }] },
    { projectId: '2', name: 'Beta', archived: true, members: [] },
  ],
};
test('project administrators get project-only cards, system administrators also see the same standalone tools', () => {
  const cards = (systemAdmin: boolean, projectId?: string) =>
    renderToStaticMarkup(
      <AdministrationCards locale="en" systemAdmin={systemAdmin} projectId={projectId} />,
    );
  const projectAdmin = cards(false, '1');
  assert.match(projectAdmin, /technical\/administration\/members/);
  assert.match(projectAdmin, /technical\/administration\/audit/);
  assert.doesNotMatch(projectAdmin, /\/administration\/matrix/);
  for (const route of ['users', 'matrix', 'bulk', 'audit']) {
    assert.ok(cards(true, '1').includes(`"/administration/${route}"`));
    assert.ok(cards(true).includes(`"/administration/${route}"`));
  }
  assert.doesNotMatch(cards(true), /technical\/administration/);
});
test('matrix and wizard offer only registered logins, separate configured admins and expose projects without admins', () => {
  for (const mode of ['matrix', 'bulk'] as const) {
    const html = renderToStaticMarkup(
      <RoleEditor mode={mode} matrix={matrix} locale="en" onSave={() => {}} busy={false} />,
    );
    assert.match(html, /Alpha/);
    assert.match(html, /Beta/);
    assert.match(html, /alex/);
    assert.match(html, /olga/);
    assert.match(html, /<details[\s\S]*root[\s\S]*<\/details>/);
    assert.doesNotMatch(html, /<option value="root"|<input[^>]*value="root"/);
    assert.match(html, /Without project administrators/);
  }
});
test('review table marks reductions and includes unchanged assignments', () => {
  const rows = previewChanges([
    { login: 'olga', projectId: '1', previousRole: 'admin', role: 'editor' },
    { login: 'alex', projectId: '2', previousRole: '', role: 'viewer' },
    { login: 'sam', projectId: '2', previousRole: 'editor', role: 'editor' },
  ]);
  const html = renderToStaticMarkup(
    <ChangePreview locale="en" projects={matrix.projects} rows={rows} onChange={() => {}} />,
  );
  assert.match(html, /Lower access/);
  assert.match(html, /Unchanged/);
  assert.match(html, /sam/);
  assert.match(html, /Administrator/);
  assert.equal(html.match(/checked=""/g)?.length, 1);
});

test('only admins may edit and archive, only restore remains for archived projects', () => {
  const render = (role: string, archived = false) => {
    const scope = { ...project, role, archived, goal: 'A goal', description: 'Overview' };
    return renderToStaticMarkup(
      <AccessContext.Provider value={{ access: user, project: scope }}>
        <ProjectActions project={scope} locale="en" />
      </AccessContext.Provider>,
    );
  };
  assert.equal(render('editor'), '');
  const admin = render('admin');
  assert.match(admin, /Edit project/);
  assert.match(admin, /Archive project/);
  assert.doesNotMatch(admin, /Restore project/);
  const archived = render('admin', true);
  assert.match(archived, /Restore project/);
  assert.doesNotMatch(archived, /Edit project|Archive project/);
  const warning = renderToStaticMarkup(
    <ArchiveNotice
      name="Demo"
      locale="en"
      preview={{ projectId: 'p', archived: false, active: 5, pending: 7 }}
    />,
  );
  assert.match(warning, /Demo/);
  assert.match(warning, /5/);
  assert.match(warning, /7/);
});

test('read-only projects show classification evidence and GitLab proposals without AI or editing controls', () => {
  const render = (role: string, archived = false) =>
    renderToStaticMarkup(
      <AccessContext.Provider value={{ access: user, project: { ...project, role, archived } }}>
        <RunControls
          locale="en"
          onSources={() => {}}
          onRun={() => {}}
          data={{
            configured: true,
            admin: true,
            canPublish: true,
            users: [],
            reviewUsers: [],
            bindings: [],
            sources: ['test'],
            schedule: '',
            status: 'idle',
            warning: '',
            lastRun: '',
            checked: 0,
            failed: 0,
            created: 0,
          }}
        />
        <ReviewCard
          locale="en"
          projectId="p"
          admin
          onComment={() => {}}
          review={{
            id: 'r',
            canDecide: true,
            commentUrl: '',
            commentText: '',
            issue: '1',
            title: 'Review',
            url: '',
            checkedAt: '',
            updatedAt: '',
            verdict: 'collision',
            question: '',
            conflicts: [],
            proposals: [
              {
                id: 'p',
                status: 'pending_review',
                text: 'Saved proposal',
                quote: 'Quote',
                url: '',
                question: '',
                requirementId: null,
              },
            ],
          }}
        />
        <DecisionCard
          locale="en"
          projectId="p"
          configured
          showText
          version={1}
          suggestionRevision={1}
          original="Saved source"
          entry={{
            __typename: 'RequirementClassification',
            projectId: 'p',
            requirementId: 'r',
            textVersion: 1,
            revision: 1,
            status: 'confirmed',
            semanticType: 'unknown',
            representationType: 'unknown',
            digest: '',
            profile: '',
            questionVersion: '',
            errorCode: '',
            reason: '',
            source: 'user',
            rulesVersion: '',
            model: '',
            createdAt: '',
            alternatives: [],
          }}
        />
      </AccessContext.Provider>,
    );
  for (const html of [render('viewer'), render('admin', true)]) {
    assert.match(html, /Saved proposal/);
    assert.match(html, /Saved source/);
    assert.ok(html.includes(t('en', 'review.history')));
    assert.ok(!html.includes(t('en', 'explanation.title')));
    assert.doesNotMatch(html, /<form|<input|<textarea/);
    assert.ok(html.includes(t('en', 'gitlab.myAccess')));
    assert.equal(html.match(/<button/g)?.length, 1);
  }
  const editor = render('editor');
  assert.ok(!editor.includes(t('en', 'gitlab.run')));
  assert.ok(!editor.includes(t('en', 'gitlab.comment.prepare')));
  const admin = render('admin');
  assert.ok(admin.includes(t('en', 'gitlab.run')));
  assert.ok(admin.includes(t('en', 'gitlab.comment.prepare')));
  for (const key of ['gitlab.accept', 'review.reanalyze', 'explanation.title', 'review.edit'])
    assert.ok(editor.includes(t('en', key)), key);
});
test('direct token-limit links do not mount privileged forms for project administrators', () => {
  const html = renderToStaticMarkup(
    <AccessContext.Provider value={{ access: user, project: { ...project, role: 'admin' } }}>
      <TokenLimitsPage />
    </AccessContext.Provider>,
  );
  assert.doesNotMatch(html, /<form|<input/);
  assert.ok(html.includes(t('ru', 'access.forbidden')));
});

test('access invalidations refresh project roles and revisions even when cache tags include only project data', async (ctx) => {
  let role = 'admin';
  let revision = 1;
  ctx.mock.method(globalThis, 'fetch', async (path: string) => {
    const node = { ...project, role };
    const data = path.endsWith('project-detail')
      ? { currentAccess: { ...user, revision: String(revision) }, project: node }
      : {
          projectsConnection: {
            edges: [{ cursor: 'one', node }],
            totalCount: 1,
            pageInfo: { endCursor: null, hasNextPage: false },
          },
        };
    return Response.json({ data, tags: ['projects', 'project:p'] });
  });
  try {
    assert.equal((await loadProjectDetail('p')).currentAccess.revision, '1');
    assert.equal((await loadProjectList(null, false)).edges[0].node.role, 'admin');
    role = 'viewer';
    revision++;
    clientCache.invalidate(['access']);
    assert.equal((await loadProjectDetail('p')).currentAccess.revision, '2');
    assert.equal((await loadProjectList(null, false)).edges[0].node.role, 'viewer');
  } finally {
    clientCache.evict(['projects', 'project:p', 'access']);
  }
});

test('project members distinguish explicitly assigned global administrators, unassigned users and global access', () => {
  const html = renderToStaticMarkup(
    <RoleEditor
      mode="members"
      matrix={{ ...matrix, systemAdmins: ['olga'], projects: matrix.projects.slice(0, 1) }}
      locale="en"
      onSave={() => {}}
      busy={false}
    />,
  );
  assert.match(
    html,
    /Explicit members[\s\S]*olga[\s\S]*Registered users[\s\S]*alex[\s\S]*<details[\s\S]*Global access[\s\S]*olga/,
  );
});
test('global editors warn about projects without an administrator', () => {
  const html = renderToStaticMarkup(
    <RoleEditor mode="bulk" matrix={matrix} locale="en" onSave={() => {}} busy={false} />,
  );
  assert.match(html, /Projects without an administrator: 1/);
  assert.match(html, /New role · Beta/);
});
test('the empty gateway list always offers login copying even with creation rights', () => {
  const initial = { totalCount: 0, edges: [], pageInfo: { endCursor: null, hasNextPage: false } };
  const html = renderToStaticMarkup(
    <Home initial={initial} access={{ ...user, canCreateProjects: true }} />,
  );
  assert.match(html, /Скопировать логин/);
  assert.match(html, /projects\/new/);
  assert.equal(t('ru', 'access.unavailable'), 'Проект не найден или у вас нет доступа');
});
test('archive and restore audit values include the previous and new state', () => {
  assert.equal(auditValue('en', 'archive', 'true'), 'Archive');
  assert.equal(auditValue('en', 'restore', 'false'), 'Active projects');
  assert.equal(auditValue('en', 'role', 'viewer'), 'Viewer');
});

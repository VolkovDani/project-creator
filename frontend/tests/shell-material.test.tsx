import assert from 'node:assert/strict';
import test from 'node:test';
import { PathnameContext } from 'next/dist/shared/lib/hooks-client-context.shared-runtime';
import { renderToStaticMarkup } from 'react-dom/server';
import ProjectShell from '../app/projects/[id]/ProjectShell.tsx';
import ProjectPage from '../app/projects/[id]/page.tsx';
import { t } from '../lib/i18n.ts';

test('the overview labels and counts the section links available to a viewer', () => {
  const project = {
    id: 'demo',
    name: 'Inbox',
    role: 'viewer',
    archived: false,
    goal: 'Track requests',
    description: 'Requests from users',
  };
  const currentAccess = {
    login: 'viewer',
    gateway: true,
    canCreateProjects: false,
    systemAdmin: false,
    revision: '1',
  };
  const data = { project, currentAccess, analysisDefaultThreshold: 0.65 };
  const html = renderToStaticMarkup(
    <PathnameContext.Provider value="/projects/demo">
      <ProjectShell id={project.id} initial={{ data }}>
        <ProjectPage />
      </ProjectShell>
    </PathnameContext.Provider>,
  );
  const main = html.match(/<main\b[^>]*>([\s\S]*?)<\/main>/)?.[1];
  assert.ok(main);
  const links = [...main.matchAll(/<a\b[^>]*href="(\/projects\/demo\/[^"]+)"/g)];
  assert.ok(links.length > 0);
  assert.ok(main.includes(t('ru', 'ui.sections')));
  assert.ok(main.includes(t('ru', 'list.total', { total: links.length })));
  assert.ok(!main.includes(t('ru', 'access.edit')));
});

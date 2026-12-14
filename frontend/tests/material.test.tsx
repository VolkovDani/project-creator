import assert from 'node:assert/strict';
import test from 'node:test';
import { renderToStaticMarkup } from 'react-dom/server';
import contract from '../../contracts/project.json' with { type: 'json' };
import Home from '../app/Home.tsx';
import ProjectForm from '../app/projects/ProjectForm.tsx';

test('initial project HTML has native filter buttons and separate navigation links', () => {
  const project = {
    id: 'demo',
    name: 'Inbox',
    goal: 'Track requests',
    role: 'editor',
    archived: false,
  };
  const page = renderToStaticMarkup(
    <Home
      access={{
        login: '',
        gateway: false,
        canCreateProjects: true,
        systemAdmin: false,
        revision: '0',
      }}
      initial={{
        edges: [{ cursor: 'one', node: project }],
        totalCount: 1,
        pageInfo: { endCursor: null, hasNextPage: false },
      }}
    />,
  );
  const group = page.match(/<fieldset\b[^>]*>[\s\S]*?<\/fieldset>/)?.[0];
  assert.ok(group);
  assert.match(group, /aria-label="Проекты"/);
  assert.deepEqual(
    [...group.matchAll(/aria-pressed="(true|false)"/g)].map((match) => match[1]),
    ['true', 'false'],
  );
  assert.equal(group.match(/<button\b[^>]*type="button"/g)?.length, 2);
  assert.match(page, /<a\b[^>]*href="\/projects\/new"/);
  assert.match(page, /<article\b[^>]*>[\s\S]*?<a\b[^>]*href="\/projects\/demo"/);
});

test('project edit fields expose contract requirements and keep cancel separate from submit', () => {
  const html = renderToStaticMarkup(
    <ProjectForm
      project={{ id: 'p', name: 'Demo', goal: 'Test', description: 'Private & public' }}
      onSaved={() => {}}
      onCancel={() => {}}
    />,
  );
  for (const [key, rule] of Object.entries(contract.fields)) {
    const id = `project-${key}`;
    assert.ok(html.includes(`for="${id}"`));
    const control = html.match(new RegExp(`<(?:input|textarea)\\b[^>]*id="${id}"[^>]*>`))?.[0];
    assert.ok(control);
    assert.equal(control.includes('required=""'), rule.required);
    assert.ok(!control.includes('aria-describedby'));
  }
  assert.match(html, /<textarea\b[^>]*>Private &amp; public<\/textarea>/);
  assert.match(html, /<button\b[^>]*type="submit"/);
  assert.match(html, /<button\b[^>]*type="button"/);
});

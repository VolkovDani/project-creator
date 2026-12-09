import { readdir, readFile } from 'node:fs/promises';
import { expect } from '@playwright/test';
import { mockBackend, observeBackend, test } from './backend';
import { nextBackend } from './backend-env';

const project = {
  id: 'ssr-test',
  name: 'Initial render',
  goal: 'Visible before hydration',
  description: 'Project details',
  createdAt: '2026-01-02T03:04:05Z',
  updatedAt: '2026-01-02T03:04:05Z',
};
const row = {
  id: 'item',
  projectId: project.id,
  text: 'Keep the original receipt',
  version: 1,
  hideSummary: true,
  createdAt: project.createdAt,
  updatedAt: project.updatedAt,
};
function connection(node: unknown) {
  return {
    edges: node ? [{ cursor: 'end', node }] : [],
    totalCount: node ? 1 : 0,
    pageInfo: { endCursor: node ? 'end' : null, hasNextPage: false },
  };
}
function fixture() {
  const calls: string[] = [];
  observeBackend(({ operationName }) => calls.push(operationName));
  mockBackend(({ payload, fulfill }) => {
    const data: Record<string, unknown> = {
      ProjectDetail: { project, analysisDefaultThreshold: 0.65 },
      ProjectConnection: { projectsConnection: connection(project) },
      RequirementConnection: { requirementsConnection: connection(row) },
      RequirementSummariesByIds: { requirementSummariesByIds: [] },
      FailedRequirementSummaryCount: { failedRequirementSummaryCount: 0 },
      RequirementClassification: { requirementClassification: null },
      RequirementGlossary: { requirementGlossary: { version: 1, matches: [] } },
    };
    return fulfill({
      json: { data: data[payload.operationName] },
      headers: { 'x-project-creator-event-id': 'before-hydration' },
    });
  });
  return calls;
}

function checkPublicContent(body: string) {
  for (const value of [
    nextBackend.PROJECT_CREATOR_TOKEN,
    nextBackend.PROJECT_CREATOR_GRAPHQL_URL,
    'PROJECT_CREATOR_TOKEN',
    'PROJECT_CREATOR_GRAPHQL_URL',
    'OperationDefinition',
    '/api/graphql',
  ]) {
    expect(body.includes(value), value).toBe(false);
  }
  expect(body).not.toMatch(
    /\b(?:query|mutation)\s+(?:ProjectDetail|RequirementConnection|CreateProject)\s*\(/,
  );
}

for (const [path, text, operation, selector] of [
  ['/', project.name, 'ProjectConnection', 'article h2'],
  ['/projects/ssr-test', project.goal, 'ProjectDetail', 'p.user-content'],
  ['/projects/ssr-test/requirements', row.text, 'RequirementConnection', '#requirement-row-item'],
] as const) {
  test('private initial HTML and one cold read for ' + path, async ({ page }) => {
    const calls = fixture();
    const errors: string[] = [];
    page.on('pageerror', (err) => errors.push(err.message));
    page.on('console', (message) => {
      if (message.type() === 'error') errors.push(message.text());
    });
    const events = page.waitForRequest((r) => r.url().endsWith('/api/events'));
    const res = await page.goto(path);
    expect(res?.headers()['cache-control']).toContain('no-store');
    const html = (await res?.text()) ?? '';
    checkPublicContent(html);
    expect(html.replace(/<script\b[^>]*>[\s\S]*?<\/script>/gi, '')).toContain(text);
    expect((await events).headers()['last-event-id']).toBe('before-hydration');
    await expect(page.locator(selector).first()).toContainText(text);
    await page.getByRole('combobox').first().selectOption('en');
    await expect(page.locator('html')).toHaveAttribute('lang', 'en');
    expect(calls.filter((name) => name === operation)).toHaveLength(1);
    expect(calls.filter((name) => name === 'ProjectDetail')).toHaveLength(path === '/' ? 0 : 1);
    expect(errors).toEqual([]);
  });
}

test('forbidden, missing and empty results stay isolated across requests and RSC', async ({
  request,
}) => {
  const calls = fixture();
  const url = '/projects/ssr-test/requirements';
  const first = await request.get(url);
  expect(await first.text()).toContain(row.text);
  calls.length = 0;
  let denied = true;
  mockBackend(({ payload, fulfill }) => {
    if (payload.operationName === 'ProjectConnection')
      return fulfill({ json: { data: { projectsConnection: connection(null) } } });
    if (denied)
      return fulfill({ status: 403, json: { errors: [{ message: 'private upstream details' }] } });
    return fulfill({ json: { data: { project: null, analysisDefaultThreshold: 0.65 } } });
  });
  for (const headers of [{ RSC: '1' }, { RSC: '0' }]) {
    const response = await request.get(url, { headers });
    const text = await response.text();
    checkPublicContent(text);
    expect(text).not.toContain('private upstream details');
    expect(text).not.toContain(row.text);
    expect(text).not.toContain(project.name);
    denied = false;
  }
  expect(calls).not.toContain('RequirementConnection');
  expect(await (await request.get('/')).text()).not.toContain(project.name);
});

test('health is independent of Go and browser bundles contain no GraphQL documents', async ({
  request,
}) => {
  const calls = fixture();
  expect(await (await request.get('/api/health')).json()).toEqual({ status: 'ok' });
  expect((await request.post('/api/graphql', { data: { query: '{project{id}}' } })).status()).toBe(
    404,
  );
  expect(calls).toEqual([]);
  const dir = '.next/static/chunks';
  for (const name of await readdir(dir, { recursive: true })) {
    if (name.endsWith('.js')) checkPublicContent(await readFile(dir + '/' + name, 'utf8'));
  }
});

test('all three direct links show useful HTML with JavaScript disabled', async ({
  browser,
  baseURL,
}) => {
  fixture();
  const context = await browser.newContext({ javaScriptEnabled: false, baseURL });
  try {
    const page = await context.newPage();
    for (const [path, text] of [
      ['/', project.name],
      ['/projects/ssr-test', project.goal],
      ['/projects/ssr-test/requirements', row.text],
    ]) {
      await page.goto(path);
      await expect(page.getByText(text, { exact: true }).first()).toBeVisible();
    }
  } finally {
    await context.close();
  }
});

test('one project retry restores the requested requirements after an upstream failure', async ({
  page,
}) => {
  fixture();
  let failed = false;
  mockBackend(({ payload, fulfill, fallback }) => {
    if (payload.operationName !== 'ProjectDetail' || failed) return fallback();
    failed = true;
    return fulfill({ status: 503, json: { errors: [{ message: 'private upstream details' }] } });
  });
  await page.goto('/projects/ssr-test/requirements');
  await page.getByRole('button', { name: 'Повторить', exact: true }).click();
  await expect(page.locator('#requirement-row-item')).toHaveText(row.text);
});

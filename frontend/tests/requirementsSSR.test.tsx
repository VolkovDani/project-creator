import assert from 'node:assert/strict';
import test from 'node:test';
import { SearchParamsContext } from 'next/dist/shared/lib/hooks-client-context.shared-runtime';
import { renderToStaticMarkup } from 'react-dom/server';
import Requirements from '../app/projects/[id]/Requirements.tsx';
import type { RequirementConnectionQuery } from '../lib/generated.ts';
import { t } from '../lib/i18n.ts';

type Page = RequirementConnectionQuery['requirementsConnection'];
const createdAt = '2026-04-03T22:30:00Z';

const node = {
  id: 'one',
  identifier: 'R-1',
  projectId: 'demo',
  version: 1,
  text: 'Store the receipt',
  hideSummary: true,
  createdAt,
  updatedAt: createdAt,
};

function render(initial: Page | null, search = '') {
  return renderToStaticMarkup(
    <SearchParamsContext.Provider value={new URLSearchParams(search)}>
      <Requirements projectId="demo" projectName="Demo" locale="en" initial={initial} />
    </SearchParamsContext.Provider>,
  );
}

test('the first requirements page renders rows, the cursor control and stable dates in HTML', () => {
  const html = render({
    edges: [{ cursor: 'next', node }],
    totalCount: 2,
    pageInfo: { hasNextPage: true, endCursor: 'next' },
  });
  assert.ok(html.includes('id="requirement-row-one"'));
  assert.ok(html.includes('Store the receipt'));
  assert.ok(html.includes(t('en', 'list.more')));
  assert.ok(html.includes(`>${createdAt}</time>`));
  const empty = render({
    edges: [],
    totalCount: 0,
    pageInfo: { hasNextPage: false, endCursor: null },
  });
  assert.ok(empty.includes(t('en', 'requirements.empty')));
  assert.ok(!empty.includes('Store the receipt'));
  assert.ok(!empty.includes(t('en', 'list.more')));
});

test('a failed requirements request renders a retry without exposing previous rows', () => {
  const html = render(null);
  assert.ok(html.includes(t('en', 'ui.retry')));
  assert.ok(!html.includes('Store the receipt'));
  assert.ok(!html.includes(t('en', 'requirements.empty')));
});

test('a direct requirement link selects and highlights the requested row in the initial page', () => {
  const html = render(
    {
      edges: [
        { cursor: 'a', node },
        { cursor: 'b', node: { ...node, id: 'two', text: 'Read the receipt' } },
      ],
      totalCount: 2,
      pageInfo: { hasNextPage: false, endCursor: 'b' },
    },
    'requirement=two&version=1&start=0&end=4',
  );
  assert.ok(html.includes('id="requirement-two"'));
  assert.ok(html.includes('<mark data-candidate="">Read</mark>'));
  assert.ok(!html.includes('id="requirement-one"'));
});

import { expect, type Page } from '@playwright/test';
import { mockBackend, test } from './backend';
import { expectLayout } from './layout-assertions';

async function workspace(page: Page, expectedIssues = ['123#7', '123#9']) {
  const projectId = 'demo';
  const url = 'https://gitlab.example/team/app/-/issues/7';
  const proposals = ['a', 'b', 'c'].map((id) => ({
    id,
    status: 'pending_review',
    text: `Draft ${id}`,
    quote: 'Notify managers',
    question: '',
    url,
    requirementId: '',
  }));
  const review = {
    id: 'review',
    canDecide: true,
    commentUrl: '',
    commentText: '',
    issue: '123#7',
    title: 'New access rules',
    url,
    checkedAt: '2026-12-11T03:00:00Z',
    updatedAt: '2026-12-10T12:00:00Z',
    verdict: 'collision',
    question: '',
    conflicts: [
      {
        requirementId: 'rule-4',
        identifier: 'R-4',
        version: 2,
        quote: 'Guests can edit',
        url,
        requirementQuote: 'Guests cannot edit',
        explanation: 'Different permissions',
      },
    ],
    proposals,
  };
  const secondary = {
    ...review,
    id: 'different',
    issue: '123#9',
    title: 'Other issue',
    url: 'https://gitlab.example/team/app/-/issues/9',
    verdict: 'compatible',
    conflicts: [],
    proposals: [],
  };
  const state = {
    decisions: [] as unknown[],
    posts: [] as unknown[],
    grants: [] as { user: string; access: string }[],
    changes: [] as unknown[],
    status: 'idle',
    visible: true,
    configured: true,
    admin: true,
    canPublish: true,
    added: false,
    review,
  };
  const pageInfo = { endCursor: null, hasNextPage: false };
  await page.addInitScript(() => {
    localStorage.setItem('project-creator-locale', 'en');
    // Exercise keyboard pagination on both viewports.
    window.IntersectionObserver = class extends IntersectionObserver {
      override observe() {}
    };
    const original = window.fetch;
    window.fetch = (input, init) => {
      if (String(input) !== '/api/events') return original(input, init);
      const stream = new ReadableStream<Uint8Array>({
        start(controller) {
          let sequence = 0;
          for (const tag of ['gitlab', 'test-cases'])
            window.addEventListener(tag, () =>
              controller.enqueue(
                new TextEncoder().encode(
                  `id: ${++sequence}\nevent: cache.invalidate\ndata: {"schemaVersion":1,"keys":["project:demo:${tag}"]}\n\n`,
                ),
              ),
            );
        },
      });
      return Promise.resolve(
        new Response(stream, { headers: { 'content-type': 'text/event-stream' } }),
      );
    };
  });
  mockBackend((route) => {
    const { operationName, variables } = route.payload;
    const { admin, configured, visible, status, canPublish, decisions, grants } = state;
    let data: unknown;
    switch (operationName) {
      case 'GitLabReviews':
        expect(variables.projectId).toBe(projectId);
        data = {
          gitLabReviews: {
            configured,
            admin: configured && admin,
            canPublish,
            users: admin ? ['Alex', 'Viewer'] : [],
            reviewUsers: admin ? ['Alex'] : [],
            sources: state.added ? ['123', '456'] : ['123'],
            bindings: [
              {
                source: '123',
                name: 'team/app',
                url: 'https://gitlab.example/team/app',
                access: admin ? 'admin' : 'read',
                grants,
              },
              ...(state.added
                ? [
                    {
                      source: '456',
                      name: 'team/new',
                      url: 'https://gitlab.example/team/new',
                      access: 'admin',
                      grants: [],
                    },
                  ]
                : []),
            ],
            schedule: '03:00 UTC',
            status,
            warning: !visible && variables.after ? 'outdated' : '',
            lastRun: status === 'idle' ? '' : review.checkedAt,
            checked: 1,
            created: 3,
            failed: 0,
            items: visible
              ? [review, secondary].filter(
                  (item) =>
                    (!variables.search || item.title.includes(variables.search)) &&
                    (!variables.filter || item.verdict === variables.filter),
                )
              : [],
            pageInfo:
              configured && !visible && !variables.after
                ? { endCursor: 'older', hasNextPage: true }
                : { endCursor: null, hasNextPage: false },
          },
        };
        break;
      case 'GitLabIssues':
        data = {
          gitLabIssues: {
            items: [review, secondary].filter(
              (item) => !variables.search || item.issue.includes(variables.search),
            ),
            warning: '',
            pageInfo,
          },
        };
        break;
      case 'ChangeGitLabSource':
        state.changes.push(variables);
        if (variables.action === 'add') state.added = true;
        if (variables.action === 'remove') state.added = false;
        if (variables.action === 'grant')
          state.grants =
            variables.access === 'none'
              ? []
              : [{ user: String(variables.user), access: String(variables.access) }];
        data = { changeGitLabSource: { status: 'ok', fieldErrors: [] } };
        break;
      case 'PublishGitLabComment':
        state.posts.push(variables);
        review.commentText = variables.text;
        review.commentUrl = `${url}#note_5`;
        data = { publishGitLabComment: { status: 'ok', fieldErrors: [] } };
        break;
      case 'StartGitLabReview':
        expect(variables).toEqual({ projectId, issues: expectedIssues });
        state.status = 'running';
        data = { startGitLabReview: { status: 'started', fieldErrors: [] } };
        break;
      case 'DecideGitLabProposal': {
        const input = variables.input;
        decisions.push(input);
        const proposal = proposals.find((item) => item.id === input.proposalId);
        if (!proposal) throw Error('Missing proposal');
        proposal.text = input.text ?? proposal.text;
        proposal.requirementId = String(
          input.requirementId ?? (input.decision === 'accept' ? 'created' : ''),
        );
        proposal.status =
          input.decision === 'accept'
            ? 'accepted'
            : input.decision === 'reject'
              ? 'rejected'
              : 'linked';
        data = { decideGitLabProposal: { status: 'ok', fieldErrors: [] } };
        break;
      }
      case 'RequirementIdentifiers':
        data = { requirementIdentifiers: [] };
        break;
      case 'ProjectAnalysisSummary':
        data = { projectAnalysis: null };
        break;
      default:
        data = {
          project: { id: projectId, name: 'Demo', goal: 'G', description: '' },
          analysisDefaultThreshold: 0.65,
        };
    }
    return route.fulfill({ json: { data } });
  });
  await page.goto('/projects/demo/analysis');
  await page.getByRole('link', { name: 'GitLab issues' }).click();
  await expect(page).toHaveTitle('GitLab issues — Project Creator');
  await expect(page.getByRole('button', { name: /New access rules/ })).toBeVisible();
  return state;
}
async function refresh(page: Page) {
  await page.evaluate(() => window.dispatchEvent(new Event('gitlab')));
}
test('checking all GitLab sources submits an explicit empty selection', async ({ page }) => {
  await workspace(page, []);
  await page.getByRole('button', { name: 'Run now' }).click();
  await page.getByRole('button', { name: 'Check all sources' }).click();
  await expect(page.getByText('In progress', { exact: false })).toBeVisible();
});

test('reviewing GitLab issues preserves drafts across a run and records each decision once', async ({
  page,
}) => {
  const state = await workspace(page);
  await page.getByRole('button', { name: /New access rules/ }).click();
  await expect(page.getByRole('link', { name: 'R-4 · Version 2' })).toHaveAttribute(
    'href',
    '/projects/demo/test-cases/source?requirement=rule-4&version=2',
  );
  await expectLayout(page);
  await page.getByRole('button', { name: 'Create', exact: true }).first().click();
  const text = page.getByLabel('Requirement text').first();
  await text.fill('Edited');
  const run = page.getByRole('button', { name: 'Run now' });
  await run.click();
  const selected = page.getByRole('button', { name: 'Check selected' });
  await expect(selected).toBeDisabled();
  await expect(page.getByRole('link', { name: 'team/app · 123#7', exact: true })).toHaveAttribute(
    'href',
    'https://gitlab.example/team/app/-/issues/7',
  );
  await page.getByLabel('Project or epic', { exact: true }).selectOption('123');
  await page.getByLabel('Title or #number').fill('#7');
  await expect(page.getByRole('checkbox', { name: /Other issue/ })).toHaveCount(0);
  await page.getByRole('checkbox', { name: /New access rules/ }).check();
  await page.getByLabel('Title or #number').clear();
  await page.getByRole('checkbox', { name: /Other issue/ }).check();
  await expectLayout(page);
  await selected.click();
  await expect(page.getByText('In progress', { exact: false })).toBeVisible();
  await expect(run).toBeDisabled();
  state.status = 'completed';
  await refresh(page);
  await expect(run).toBeEnabled();
  await expect(text).toHaveValue('Edited');
  await page.getByRole('button', { name: 'Accept and create requirement' }).first().click();
  await expect(page.getByRole('heading', { name: 'Requirement created' })).toBeVisible();
  await page.getByRole('button', { name: 'Reject', exact: true }).first().click();
  await page.getByRole('button', { name: 'Reject proposal' }).first().click();
  await expect(page.getByRole('heading', { name: 'Proposal rejected' })).toBeVisible();
  await page.getByRole('button', { name: 'Link', exact: true }).click();
  await page.getByLabel('Full ID').fill('rule-4');
  await page.getByRole('button', { name: 'Link requirement' }).click();
  await expect(
    page.getByRole('heading', { name: 'Linked to an existing requirement' }),
  ).toBeVisible();
  const identity = { projectId: 'demo', reviewId: state.review.id };
  expect(state.decisions).toEqual([
    { ...identity, proposalId: 'a', decision: 'accept', text: 'Edited' },
    { ...identity, proposalId: 'b', decision: 'reject' },
    { ...identity, proposalId: 'c', decision: 'link', requirementId: 'rule-4' },
  ]);
  await page.reload();
  await page.getByRole('button', { name: /New access rules/ }).click();
  await expect(page.getByText('Edited', { exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Reject', exact: true })).toHaveCount(0);
  await expectLayout(page);
  state.visible = false;
  await page.evaluate(() => window.dispatchEvent(new Event('test-cases')));
  await expect(page.getByText('Edited', { exact: true })).toHaveCount(0);
  await page.getByRole('button', { name: 'Load more' }).press('Enter');
  await expect(page.getByText('No issue reviews are available.')).toBeVisible();
  await expect(page.getByRole('main').getByRole('alert')).toContainText(
    'Check access and run the review again.',
  );
  await expect(run).toBeEnabled();
  await expectLayout(page);
  state.configured = false;
  await page.reload();
  await expect(page.getByRole('heading', { name: 'GitLab issues' })).toBeVisible();
  await expect(page.getByText(/GitLab review is disabled/)).toBeVisible();
  await expect(run).toHaveCount(0);
});

test('search, filter, drill down and preview before posting or updating a GitLab comment', async ({
  page,
}) => {
  const state = await workspace(page);
  const search = page.getByRole('searchbox', { name: 'Search issues' });
  await search.fill('Other');
  await expect(page.getByRole('button', { name: /New access rules/ })).toHaveCount(0);
  await page.getByRole('button', { name: /Other issue/ }).click();
  await expect(page.getByRole('heading', { name: 'No conflict found' })).toBeVisible();
  if ((page.viewportSize()?.width ?? 0) < 720)
    await page.getByRole('button', { name: 'All issues' }).click();
  await search.clear();
  await page.getByRole('button', { name: 'Filter by review result' }).click();
  await page.getByLabel('Review result', { exact: true }).selectOption('collision');
  await page.getByRole('button', { name: /New access rules/ }).click();
  state.canPublish = false;
  await refresh(page);
  await page.getByRole('button', { name: 'Prepare comment' }).click();
  await expect(page.getByText(/Preview only/)).toBeVisible();
  const draft = page.getByLabel('Text for GitLab');
  await expect(draft).not.toHaveValue(/Guests cannot edit|R-4/);
  await page.getByRole('button', { name: 'Preview', exact: true }).click();
  await expect(page.getByRole('button', { name: 'Publish to GitLab' })).toHaveCount(0);
  await page.getByRole('button', { name: 'Back to GitLab issues' }).click();
  state.canPublish = true;
  await refresh(page);
  await page.getByRole('button', { name: 'Prepare comment' }).click();
  await draft.fill('Please clarify.');
  await page.getByRole('button', { name: 'Preview', exact: true }).click();
  await expect(page.getByText('Please clarify.', { exact: true })).toBeVisible();
  await expectLayout(page);
  expect(state.posts).toHaveLength(0);
  await page.getByRole('button', { name: 'Publish to GitLab' }).click();
  await expect(page.getByRole('link', { name: 'Comment in GitLab' })).toHaveAttribute(
    'href',
    `${state.review.url}#note_5`,
  );
  await page.getByRole('button', { name: 'Update comment' }).click();
  await expect(draft).toHaveValue('Please clarify.');
  await draft.fill('Changed question');
  await page.getByRole('button', { name: 'Preview', exact: true }).click();
  await page.getByRole('button', { name: 'Confirm update in GitLab' }).click();
  await expect(page.getByRole('button', { name: 'Update comment' })).toBeVisible();
  expect(state.posts).toEqual(
    ['Please clarify.', 'Changed question'].map((text) => ({
      projectId: 'demo',
      reviewId: 'review',
      confirmed: true,
      text,
    })),
  );
  await page.getByRole('button', { name: 'Update comment' }).click();
  await draft.fill('Secret draft');
  state.admin = false;
  state.review.canDecide = false;
  await refresh(page);
  await expect(page.getByRole('button', { name: 'My access' })).toBeVisible();
  await expect(draft).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Create', exact: true })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Run now' })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Update comment' })).toHaveCount(0);
});

test('GitLab administrators manage sources and named grants without sending a comment', async ({
  page,
}) => {
  const state = await workspace(page);
  await page.getByRole('button', { name: 'Sources', exact: true }).click();
  await page.getByRole('button', { name: 'Test access' }).click();
  await expect(page.getByText('Access confirmed.')).toBeVisible();
  await page.getByLabel('Add a project or epic').fill('https://gitlab.example/team/new');
  await page.getByRole('button', { name: 'Connect', exact: true }).click();
  await expect(page.getByRole('link', { name: 'team/new' })).toBeVisible();
  await expectLayout(page);
  await page.getByRole('button', { name: 'Access', exact: true }).click();
  await page.getByRole('combobox', { name: 'Team member', exact: true }).selectOption('Viewer');
  await expect(
    page.getByLabel('Access for Viewer to team/app').locator('option[value="review"]'),
  ).toHaveCount(0);
  await page.getByRole('combobox', { name: 'Team member', exact: true }).selectOption('Alex');
  const grant = page.getByLabel('Access for Alex to team/app');
  for (const access of ['read', 'review', 'none']) {
    await grant.selectOption(access);
    await expect(grant).toHaveValue(access);
  }
  await expectLayout(page);
  await page.getByRole('button', { name: 'Projects and epics' }).click();
  const disconnect = page.getByRole('button', { name: 'Disconnect team/new' });
  await disconnect.click();
  await expect(page.getByRole('button', { name: 'Cancel' })).toBeFocused();
  await page.keyboard.press('Escape');
  await disconnect.click();
  await page.getByRole('dialog').getByRole('button', { name: 'Disconnect', exact: true }).click();
  await expect(page.getByText('Source disconnected.')).toBeVisible();
  await expect(disconnect).toHaveCount(0);
  expect(state.changes).toEqual([
    { projectId: 'demo', source: '123', action: 'test' },
    { projectId: 'demo', source: 'https://gitlab.example/team/new', action: 'add' },
    ...['read', 'review', 'none'].map((access) => ({
      projectId: 'demo',
      source: '123',
      action: 'grant',
      user: 'Alex',
      access,
    })),
    { projectId: 'demo', source: '456', action: 'remove' },
  ]);
  expect(state.posts).toHaveLength(0);
});

test('the first invalidation after changing an infinite list filter clears revoked results', async ({
  page,
}) => {
  const state = await workspace(page);
  await page.getByRole('searchbox', { name: 'Search issues' }).fill('New');
  await expect(page.getByRole('button', { name: /Other issue/ })).toHaveCount(0);
  const review = page.getByRole('button', { name: /New access rules/ });
  await expect(review).toBeVisible();
  state.visible = false;
  await refresh(page);
  await expect(review).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Load more' })).toBeVisible();
});

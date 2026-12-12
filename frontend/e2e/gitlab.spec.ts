import { expect } from '@playwright/test';
import { mockBackend, test } from './backend';
import { expectLayout } from './layout-assertions';

test('reviewing GitLab issues preserves drafts across a run and records each decision once', async ({
  page,
}) => {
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
  const decisions: unknown[] = [];
  let status = 'idle';
  let visible = true;
  let configured = true;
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
          for (const tag of ['gitlab', 'test-cases'])
            window.addEventListener(tag, () =>
              controller.enqueue(
                new TextEncoder().encode(
                  `id: 1\nevent: cache.invalidate\ndata: {"schemaVersion":1,"keys":["project:demo:${tag}"]}\n\n`,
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
    let data: unknown;
    switch (operationName) {
      case 'GitLabReviews':
        expect(variables.projectId).toBe(projectId);
        data = {
          gitLabReviews: {
            configured,
            sources: ['123'],
            schedule: '03:00 UTC',
            status,
            warning: !visible && variables.after ? 'outdated' : '',
            lastRun: status === 'idle' ? '' : review.checkedAt,
            checked: 1,
            created: 3,
            failed: 0,
            items: visible ? [review] : [],
            pageInfo:
              configured && !visible && !variables.after
                ? { endCursor: 'older', hasNextPage: true }
                : { endCursor: null, hasNextPage: false },
          },
        };
        break;
      case 'StartGitLabReview':
        expect(variables).toEqual({ projectId, issue: '123#7' });
        status = 'running';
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
  await expect(page.getByRole('link', { name: 'R-4 · Version 2' })).toHaveAttribute(
    'href',
    '/projects/demo/test-cases/source?requirement=rule-4&version=2',
  );
  await expectLayout(page);
  const text = page.getByLabel('Requirement text').first();
  await text.fill('Edited');
  await page.getByLabel('One issue').fill('123#7');
  const run = page.getByRole('button', { name: 'Run now' });
  await run.click();
  await expect(page.getByText('In progress', { exact: false })).toBeVisible();
  await expect(run).toBeDisabled();
  status = 'completed';
  await page.evaluate(() => window.dispatchEvent(new Event('gitlab')));
  await expect(run).toBeEnabled();
  await expect(text).toHaveValue('Edited');
  await page.getByRole('button', { name: 'Accept and create requirement' }).first().click();
  await expect(page.getByRole('heading', { name: 'Requirement created' })).toBeVisible();
  await page.getByRole('button', { name: 'Reject proposal' }).first().click();
  await expect(page.getByRole('heading', { name: 'Proposal rejected' })).toBeVisible();
  await page.getByLabel('Full ID').fill('rule-4');
  await page.getByRole('button', { name: 'Link requirement' }).click();
  await expect(
    page.getByRole('heading', { name: 'Linked to an existing requirement' }),
  ).toBeVisible();
  const identity = { projectId, reviewId: review.id };
  expect(decisions).toEqual([
    { ...identity, proposalId: 'a', decision: 'accept', text: 'Edited' },
    { ...identity, proposalId: 'b', decision: 'reject' },
    { ...identity, proposalId: 'c', decision: 'link', requirementId: 'rule-4' },
  ]);
  await page.reload();
  await expect(page.getByText('Edited', { exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Reject proposal' })).toHaveCount(0);
  await expectLayout(page);
  visible = false;
  await page.evaluate(() => window.dispatchEvent(new Event('test-cases')));
  await expect(page.getByText('Edited', { exact: true })).toHaveCount(0);
  await page.getByRole('button', { name: 'Load more' }).press('Enter');
  await expect(page.getByText('No issue reviews are available.')).toBeVisible();
  await expect(page.getByRole('main').getByRole('alert')).toContainText(
    'Check access and run the review again.',
  );
  await expect(run).toBeEnabled();
  await expectLayout(page);
  configured = false;
  await page.reload();
  await expect(page.getByRole('heading', { name: 'GitLab issues' })).toBeVisible();
  await expect(page.getByText(/GitLab review is disabled/)).toBeVisible();
  await expect(run).toHaveCount(0);
});

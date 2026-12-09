import { expect } from '@playwright/test';
import { mockBackend, test } from './backend';

test('starts impact review explicitly and decides each suggested edit independently', async ({
  page,
}) => {
  const projectId = 'demo';
  const requirementId = 'release';
  const reportId = 'impact-1';
  const runUrl = `/projects/${projectId}/test-cases/impact?requirement=${requirementId}`;
  const sourceUrl = `/projects/${projectId}/test-cases/source?requirement=${requirementId}&version=3`;
  const citation = { requirementId, version: 3, start: 5, end: 15, quote: 'supervisor' };
  const previous = {
    version: 2,
    text: 'Release the item immediately.',
    classificationRevision: 2,
    semanticType: 'business_rule',
    representationType: 'acceptance_criterion',
  };
  const effective = { ...previous, version: 3, text: 'Need supervisor approval.' };
  const decisions: unknown[] = [];
  let starts = 0;
  const edit = {
    fieldId: 'expectation:release',
    before: 'Release the item immediately.',
    after: 'Request supervisor approval.',
    role: 'Operator',
    state: 'Ready to release',
    preconditions: 'Operator signed in',
    reason: 'Release now requires supervisor approval.',
    decision: '',
    citations: [{ requirementId, version: 2, start: 0, end: 7, quote: 'Release' }, citation],
  };
  const report = {
    id: reportId,
    requirementId,
    previousVersion: 2,
    effectiveVersion: 3,
    incomplete: true,
    examined: [
      { id: 'linked', title: 'Linked release test' },
      { id: 'supervisor', title: 'Unchanged supervisor test' },
    ],
    candidates: [{ id: 'paraphrase', title: 'Retrieved release paraphrase' }],
    edits: [
      { ...edit, id: 'approved', caseId: 'linked', caseTitle: 'Operator release' },
      { ...edit, id: 'rejected', caseId: 'paraphrase', caseTitle: 'Release paraphrase' },
      { ...edit, id: 'stale', caseId: 'other', caseTitle: 'Changed release check' },
      { ...edit, id: 'stale-case', caseId: 'revised', caseTitle: 'Concurrent case edit' },
    ],
  };
  await page.route('**/api/events', (route) =>
    route.fulfill({ contentType: 'text/event-stream', body: ': heartbeat\n\n' }),
  );
  mockBackend((route) => {
    const { operationName, variables } = route.payload;
    let data: unknown;
    switch (operationName) {
      case 'ProjectDetail':
        data = { project: { id: projectId, name: 'Проект', description: '', goal: '' } };
        break;
      case 'TestCaseSource':
        expect(variables).toMatchObject({ projectId, requirementId });
        data = {
          testCaseSource: {
            requirementId,
            currentVersion: 3,
            archived: false,
            activationRevision: 2,
            effective,
            revision: variables.version === 2 ? previous : effective,
          },
        };
        break;
      case 'ProjectTestCase':
        expect(variables).toEqual({ projectId, id: 'linked' });
        data = {
          testCase: {
            id: 'linked',
            projectId,
            revision: 2,
            title: 'Operator release',
            productRole: edit.role,
            initialState: edit.state,
            preconditions: edit.preconditions,
            coverage: [],
            passCriteria: [],
            steps: [
              {
                id: 'release',
                action: 'Submit the item.',
                expectedOutcome: edit.after,
                evidence: [],
              },
            ],
          },
        };
        break;
      case 'StartTestCaseImpact':
        expect(variables).toEqual({ projectId, requirementId, locale: 'ru' });
        starts++;
        data = { startTestCaseImpact: { report, status: 'ready' } };
        break;
      case 'TestCaseImpact':
        expect(variables).toEqual({ projectId, id: reportId });
        data = { testCaseImpact: report };
        break;
      case 'DecideTestCaseImpactEdit': {
        expect(variables).toMatchObject({ projectId, reportId });
        decisions.push(variables);
        const proposal = report.edits.find((item) => item.id === variables.editId);
        if (!proposal) throw Error('unknown proposal');
        const status = proposal.id.startsWith('stale')
          ? proposal.id === 'stale'
            ? 'stale_source'
            : 'stale_case'
          : variables.decision === 'APPROVE'
            ? 'applied'
            : 'rejected';
        if (status === 'applied' || status === 'rejected')
          proposal.decision = variables.decision.toLowerCase();
        data = { decideTestCaseImpactEdit: { status } };
        break;
      }
      default:
        data = {};
    }
    return route.fulfill({ json: { data } });
  });
  await page.goto(sourceUrl);
  await page.getByRole('main').getByRole('link', { name: 'Влияние на тест-кейсы' }).click();
  await expect(page).toHaveURL(runUrl);
  const review = page.getByRole('region', { name: 'Влияние на тест-кейсы' });
  const start = review.getByRole('button', { name: 'Проверить влияние изменения' });
  await expect(start).toBeVisible();
  expect(starts).toBe(0);
  await start.click();
  await expect(review.getByText('Версии требования 2 → 3')).toBeVisible();
  await expect(review.getByText('Unchanged supervisor test')).toBeVisible();
  await expect(review.getByText('Retrieved release paraphrase')).toBeVisible();
  await expect(review.getByText(/покрытие неполное/i)).toBeVisible();
  const approve = review.getByRole('article', { name: 'Operator release' });
  const reject = review.getByRole('article', { name: 'Release paraphrase' });
  const stale = review.getByRole('article', { name: 'Changed release check' });
  const staleCase = review.getByRole('article', { name: 'Concurrent case edit' });
  await expect(approve.getByText(edit.before)).toBeVisible();
  await expect(approve.getByText(edit.after)).toBeVisible();
  await expect(approve.getByText(edit.state)).toBeVisible();
  await expect(approve.getByRole('link', { name: citation.quote })).toHaveAttribute(
    'href',
    `/projects/${projectId}/test-cases/source?requirement=${requirementId}&version=3&start=5&end=15`,
  );
  await approve.getByRole('button', { name: 'Принять правку' }).click();
  await expect(approve.getByText('Правка применена.')).toBeVisible();
  await expect(reject.getByRole('button', { name: 'Отклонить правку' })).toBeEnabled();
  await reject.getByRole('button', { name: 'Отклонить правку' }).click();
  await expect(reject.getByText('Правка отклонена.')).toBeVisible();
  await stale.getByRole('button', { name: 'Принять правку' }).click();
  await expect(stale.getByRole('alert')).toContainText('Создайте новый отчёт');
  await expect(stale.getByRole('button', { name: 'Принять правку' })).toBeDisabled();
  await staleCase.getByRole('button', { name: 'Принять правку' }).click();
  await expect(staleCase.getByRole('alert')).toContainText('Тест-кейс изменился');
  await expect(start).toBeEnabled();
  await page.reload();
  await expect(approve.getByText('Правка применена.')).toBeVisible();
  await expect(reject.getByText('Правка отклонена.')).toBeVisible();
  expect(starts).toBe(1);
  expect(decisions.map((value) => (value as { decision: string }).decision)).toEqual([
    'APPROVE',
    'REJECT',
    'APPROVE',
    'APPROVE',
  ]);
  await approve.getByRole('link', { name: 'Operator release' }).click();
  await expect(page.locator('[id="test-case-field-expectation:release"]')).toHaveText(edit.after);
  await page.goBack();
  await approve.getByRole('link', { name: 'Release', exact: true }).click();
  await expect(page.locator('mark')).toHaveText('Release');
  await page.getByRole('link', { name: 'Действующая версия' }).click();
  await expect(page.getByText(effective.text)).toBeVisible();
});

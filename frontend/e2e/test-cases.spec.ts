import { expect, type Page } from '@playwright/test';
import { mockBackend, test } from './backend';
import { openProjectMenu } from './layout-assertions';

const base = '/projects/demo';
const requirementId = 'requirement-1';
const caseId = 'case-1';
const historicalText = '😀 A confirmed login rule.';
const effectiveText = 'The current confirmed login rule.';
const revision = (version: number, text: string) => ({
  version,
  text,
  classificationRevision: version,
  semanticType: 'business_requirement',
  representationType: 'acceptance_criterion',
});

async function fixture(page: Page, initialCase: Record<string, unknown> | null = null) {
  const writes: unknown[] = [];
  let stored = initialCase;
  let effective = revision(2, effectiveText);
  let failNext = false;
  await page.route('**/api/events', (route) =>
    route.fulfill({ contentType: 'text/event-stream', body: ': heartbeat\n\n' }),
  );
  mockBackend((route) => {
    const { operationName, variables } = route.payload;
    const pageInfo = { hasNextPage: false, endCursor: null };
    let data: unknown;
    switch (operationName) {
      case 'RequirementIdentifiers':
        data = { requirementIdentifiers: [{ id: requirementId, identifier: 'ДОСТУП-1' }] };
        break;
      case 'ProjectDetail':
        data = { project: { id: 'demo', name: 'Проект', description: '', goal: '' } };
        break;
      case 'ProjectTestCases': {
        expect(variables.projectId).toBe('demo');
        const coverage = stored?.coverage as { requirementId: string }[] | undefined;
        const matches =
          !variables.requirementId ||
          coverage?.some((ref) => ref.requirementId === variables.requirementId);
        data = { testCases: { items: stored && matches ? [stored] : [], pageInfo } };
        break;
      }
      case 'RequirementConnection':
        data = {
          requirementsConnection: {
            edges: [
              {
                cursor: requirementId,
                node: {
                  id: requirementId,
                  projectId: 'demo',
                  text: historicalText,
                  version: 3,
                  createdAt: '2026-01-01',
                  updatedAt: '2026-01-02',
                },
              },
            ],
            pageInfo,
            totalCount: 1,
          },
        };
        break;
      case 'RequirementGlossary':
        data = { requirementGlossary: { matches: [] } };
        break;
      case 'ProjectTestCase':
        expect(variables.projectId).toBe('demo');
        expect(variables.id).toBe(caseId);
        data = { testCase: stored };
        break;
      case 'SaveProjectTestCase':
        expect(variables.input.projectId).toBe('demo');
        writes.push(variables.input);
        if (failNext) {
          failNext = false;
          data = {
            saveTestCase: {
              testCase: null,
              fieldErrors: [
                {
                  path: ['input', 'revision'],
                  code: 'CONFLICT',
                  messageKey: 'testCases.conflict',
                  params: [],
                },
              ],
            },
          };
          break;
        }
        stored = { ...variables.input, id: caseId, revision: stored ? 2 : 1 };
        data = { saveTestCase: { testCase: stored, fieldErrors: [] } };
        break;
      case 'AttachProjectTestCase':
        expect(variables.input).toMatchObject({ projectId: 'demo', id: caseId, revision: 1 });
        writes.push(variables.input);
        stored = { ...stored, revision: 2, coverage: [variables.input.coverage] };
        data = { attachTestCase: { testCase: stored, fieldErrors: [] } };
        break;
      case 'RequestTestCaseAssistance': {
        expect(variables.input.projectId).toBe('demo');
        const citations = [{ requirementId, version: 1, start: 2, end: 6, quote: 'Бета' }];
        const draft = variables.input.mode === 'DRAFT';
        data = {
          requestTestCaseAssistance: {
            status: 'ready',
            provenance: 'fixture-model',
            draft: draft
              ? {
                  title: 'Черновик входа',
                  role: 'Оператор',
                  initialState: 'Не вошёл',
                  preconditions: 'Есть аккаунт',
                  steps: [
                    {
                      action: 'Войти',
                      expectation: 'Открылась рабочая область.',
                      question: '',
                      citations,
                    },
                  ],
                  passCriteria: ['Открылась рабочая область.'],
                }
              : null,
            findings: draft
              ? []
              : [
                  {
                    status: 'discrepancy',
                    fieldId: 'criterion:first-criterion',
                    fieldQuote: 'Рабочая область доступна.',
                    otherFieldId: 'expectation:first-step',
                    otherFieldQuote: 'Открылась рабочая область.',
                    role: 'Оператор',
                    state: 'Не вошёл',
                    preconditions: 'Есть аккаунт',
                    reason: 'Исходник уточняет состояние.',
                    proposal: 'Открылась рабочая область.',
                    question: '',
                    citations,
                  },
                ],
          },
        };
        break;
      }
      case 'TestCaseSources':
        expect(variables).toMatchObject({ projectId: 'demo', purpose: 'EVIDENCE' });
        data = {
          testCaseSources: {
            items: [{ requirementId, revision: revision(1, historicalText) }],
            pageInfo,
          },
        };
        break;
      case 'TestCaseSource':
        expect(variables.projectId).toBe('demo');
        expect(variables.requirementId).toBe(requirementId);
        data = {
          testCaseSource: {
            requirementId,
            currentVersion: 3,
            archived: false,
            activationRevision: 1,
            effective,
            revision:
              variables.version === 2
                ? revision(2, effectiveText)
                : revision(variables.version ?? 3, historicalText),
          },
        };
        break;
      case 'SetEffectiveRequirement':
        expect(variables.input).toMatchObject({
          requirementId,
          version: 1,
          classificationRevision: 1,
          expectedClassificationRevision: 2,
          expectedActivationRevision: 1,
        });
        effective = revision(1, historicalText);
        data = {
          setEffectiveRequirementRevision: {
            source: {
              requirementId,
              currentVersion: 3,
              archived: false,
              activationRevision: 2,
              effective,
              revision: effective,
            },
            fieldErrors: [],
          },
        };
        break;
      default:
        data = {};
    }
    return route.fulfill({ json: { data } });
  });
  return {
    writes,
    conflict: () => {
      failNext = true;
    },
  };
}

async function fillCase(page: Page) {
  await page.getByLabel('Название').fill('Проверка входа');
  await page.getByLabel('Роль в продукте').fill('Оператор');
  await page.getByLabel('Начальное состояние').fill('Пользователь не вошёл.');
  await page.getByLabel('Предусловия').fill('У пользователя есть аккаунт.');
  await page.getByLabel('Действие', { exact: true }).fill('Войти');
  await page.getByLabel('Ожидаемый результат', { exact: true }).fill('Открылась рабочая область.');
  await page.getByLabel('Критерий прохождения', { exact: true }).fill('Рабочая область доступна.');
}

test('creates a manual test case, opens its details, and saves an edit with its revision', async ({
  page,
}) => {
  const { writes, conflict } = await fixture(page);
  await page.goto(base);
  await openProjectMenu(page);
  await page
    .getByRole('navigation', { name: 'Разделы проекта' })
    .getByRole('link', {
      name: 'Тест-кейсы',
    })
    .click();
  await page.getByRole('link', { name: 'Создать тест-кейс' }).click();
  await fillCase(page);
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Проверка входа' })).toBeVisible();
  await expect(page.getByText('Рабочая область доступна.')).toBeVisible();
  await page.getByRole('link', { name: 'Изменить тест-кейс' }).click();
  await page.getByLabel('Название').fill('Вход оператора');
  conflict();
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click();
  await expect(page.getByRole('main').getByRole('alert')).toContainText('Запись изменилась');
  await expect(page.getByLabel('Название')).toHaveValue('Вход оператора');
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Вход оператора' })).toBeVisible();
  expect(writes).toMatchObject([
    { title: 'Проверка входа', steps: [{ action: 'Войти' }] },
    { id: caseId, revision: 1, title: 'Вход оператора' },
    { id: caseId, revision: 1, title: 'Вход оператора' },
  ]);
});

test('shows a historical Unicode range and opens the actual effective revision', async ({
  page,
}) => {
  await fixture(page);
  await page.goto(
    `${base}/test-cases/source?requirement=${requirementId}&version=1&start=2&end=13`,
  );
  await expect(page.locator('mark')).toHaveText('A confirmed');
  await page.getByRole('link', { name: 'Действующая версия' }).click();
  await expect(page.getByText(effectiveText)).toBeVisible();
  await expect(page.locator('mark')).toHaveCount(0);
  await page.goBack();
  await page.getByRole('button', { name: 'Назначить действующей версией' }).click();
  await expect(page.getByRole('link', { name: 'Действующая версия' })).toHaveCount(0);
  await expect(page.getByText('Действующая версия · 1')).toBeVisible();
});

test('creates coverage from a selected passage and navigates to the requirement and back', async ({
  page,
}, testInfo) => {
  const { writes } = await fixture(page);
  await page.goto(`${base}/requirements?requirement=${requirementId}`);
  await expect(page.locator('#requirements-list')).toHaveAttribute('data-restored', 'true');
  if (testInfo.project.name === 'narrow')
    await expect(page.getByRole('dialog', { name: 'Сведения о требовании' })).toBeVisible();
  const original = page.getByRole('region', { name: 'Полный исходный текст требования' });
  const text = original.locator('[data-glossary-text]');
  await expect(text).toHaveText(historicalText);
  await text.evaluate((block) => {
    const node = block.firstChild;
    if (!node) throw Error('missing original text');
    const range = document.createRange();
    range.setStart(node, 3);
    range.setEnd(node, 14);
    const selection = window.getSelection();
    selection?.removeAllRanges();
    selection?.addRange(range);
  });
  await page.getByRole('link', { name: 'Создать тест-кейс' }).click();
  await fillCase(page);
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click();
  await expect
    .poll(() => writes)
    .toMatchObject([{ coverage: [{ requirementId, version: 3, start: 2, end: 13 }] }]);
  await page.getByRole('link', { name: 'Требование ДОСТУП-1, версия 3' }).click();
  await expect(page.locator('mark')).toHaveText('A confirmed');
  await page.getByRole('link', { name: 'Открыть карточку требования' }).click();
  const cases = page.locator(`#requirement-${requirementId}`).locator('summary').filter({
    hasText: 'Тест-кейсы',
  });
  await cases.click();
  await page.getByRole('link', { name: 'Проверка входа' }).click();
  await expect(page.getByRole('heading', { name: 'Проверка входа' })).toBeVisible();
});

test('attaches an existing case from a requirement card', async ({ page }) => {
  const { writes } = await fixture(page, {
    id: caseId,
    projectId: 'demo',
    revision: 1,
    title: 'Проверка входа',
    productRole: 'Оператор',
    initialState: 'Пользователь не вошёл.',
    preconditions: '',
    steps: [],
    passCriteria: [],
    coverage: [],
  });
  await page.goto(`${base}/requirements?requirement=${requirementId}`);
  const cases = page.locator(`#requirement-${requirementId}`).locator('summary').filter({
    hasText: 'Тест-кейсы',
  });
  await expect(cases.locator('.group-badge')).toHaveCount(0);
  await cases.click();
  await expect(cases.locator('.group-badge')).toHaveText('0');
  await cases.press('Space');
  await expect(cases.locator('.group-badge')).toHaveText('0');
  await cases.press('Enter');
  await page.getByRole('link', { name: 'Привязать существующий тест-кейс' }).click();
  await expect(page).toHaveURL(/\/test-cases\?mode=attach/);
  await page.getByRole('link', { name: 'Проверка входа' }).click();
  await page.getByRole('button', { name: 'Привязать тест-кейс' }).click();
  await expect(page.getByRole('heading', { name: 'Покрытие требований' })).toBeVisible();
  expect(writes).toMatchObject([{ coverage: { requirementId } }]);
});

test('explains how to prepare citation sources in an empty picker', async ({ page }) => {
  await fixture(page);
  mockBackend(async (route) => {
    if (route.payload.operationName !== 'TestCaseSources') return route.fallback();
    await route.fulfill({
      json: {
        data: { testCaseSources: { items: [], pageInfo: { endCursor: null, hasNextPage: false } } },
      },
    });
  });
  await page.goto(`${base}/test-cases?mode=create`);
  await page.getByRole('button', { name: 'Добавить цитату' }).click();
  const help = page.getByRole('button', { name: 'Какие требования можно цитировать?' });
  await help.focus();
  const tip = page.getByRole('tooltip');
  await expect(tip).toContainText('Критерий приёмки');
  await expect(tip).toContainText('последнюю версию');
  await help.press('Escape');
  await expect(tip).toBeHidden();
  await help.click();
  await expect(tip).toBeVisible();
  const link = page.getByRole('link', { name: 'Открыть требования в новой вкладке' });
  await expect(link).toHaveAttribute('href', `${base}/requirements`);
  await expect(link).toHaveAttribute('target', '_blank');
});

test('explains empty requirement coverage and how to confirm a source', async ({ page }) => {
  await fixture(page);
  mockBackend(async (route) => {
    const { operationName, variables } = route.payload;
    if (operationName !== 'TestCaseSources') return route.fallback();
    expect(variables.purpose).toBe('COVERAGE');
    await route.fulfill({
      json: {
        data: { testCaseSources: { items: [], pageInfo: { endCursor: null, hasNextPage: false } } },
      },
    });
  });
  await page.goto(`${base}/test-cases?mode=create`);
  await page.getByRole('button', { name: 'Добавить требование', exact: true }).click();
  await expect(
    page.getByText(
      'Для покрытия пока нет требований с подтверждённым смыслом «Бизнес-требование».',
    ),
  ).toBeVisible();
  const help = page.getByRole('button', { name: 'Какие требования можно связать с тест-кейсом?' });
  await help.focus();
  await expect(page.getByRole('tooltip')).toContainText('вне архива');
  await expect(page.getByRole('tooltip')).toContainText('последнюю версию');
  await expect(
    page.getByRole('link', { name: 'Открыть требования в новой вкладке' }),
  ).toHaveAttribute('target', '_blank');
});

test('citation help prefers the space above and stays visible near the top edge', async ({
  page,
}) => {
  await fixture(page);
  await page.goto(`${base}/test-cases?mode=create`);
  const addCriterion = page.getByRole('button', { name: 'Добавить критерий' });
  for (let i = 0; i < 5; i++) await addCriterion.click();
  await page.getByRole('button', { name: 'Добавить цитату' }).click();
  const help = page.getByRole('button', { name: 'Какие требования можно цитировать?' });
  const tip = page.getByRole('tooltip');
  await help.evaluate((el) => el.scrollIntoView({ block: 'center' }));
  await help.hover();
  const edges = () =>
    tip.evaluate((el) => {
      const trigger = el.previousElementSibling?.getBoundingClientRect();
      if (!trigger) throw new Error('Missing citation help button');
      const box = el.getBoundingClientRect();
      return {
        above: box.bottom <= trigger.top + 1,
        below: box.top >= trigger.bottom - 1,
        visible: box.top >= 0 && box.bottom <= window.innerHeight,
      };
    });
  await expect.poll(edges).toMatchObject({ above: true, visible: true });
  await help.focus();
  await help.evaluate((el) => el.scrollIntoView({ block: 'start' }));
  await expect.poll(edges).toMatchObject({ below: true, visible: true });
  await page.getByRole('textbox', { name: 'Критерий прохождения' }).first().click();
  await expect(tip).toBeHidden();
});

test('saves expectation evidence separately from case coverage', async ({ page }) => {
  const { writes } = await fixture(page);
  await page.goto(`${base}/test-cases?mode=create`);
  await fillCase(page);
  await page.getByRole('button', { name: 'Добавить цитату' }).click();
  await page.getByText('Требование ДОСТУП-1, версия 1').click();
  await page.getByText(historicalText).evaluate((paragraph) => {
    const node = paragraph.firstChild;
    if (!node) throw Error('missing source text');
    const range = document.createRange();
    range.setStart(node, 3);
    range.setEnd(node, 14);
    const selection = window.getSelection();
    selection?.removeAllRanges();
    selection?.addRange(range);
  });
  await page.getByRole('button', { name: 'Добавить выделенный фрагмент' }).click();
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click();
  await expect(
    page.getByRole('heading', { name: 'Основания ожидаемого результата' }),
  ).toBeVisible();
  expect(writes).toMatchObject([
    { coverage: [], steps: [{ evidence: [{ requirementId, version: 1, start: 2, end: 13 }] }] },
  ]);
});

test('a generated test case stays editable and unsaved until accepted', async ({ page }) => {
  const { writes } = await fixture(page);
  await page.goto('/projects/demo/test-cases?mode=create');
  await page.getByText('Черновик с помощником', { exact: true }).click();
  await page.getByLabel('Проверяемое поведение').fill('Пользователь входит в систему');
  await page.getByRole('button', { name: 'Создать черновик' }).click();
  await expect(page.getByRole('heading', { name: 'Черновик входа' })).toBeVisible();
  expect(writes).toHaveLength(0);
  await page.getByRole('button', { name: 'Перенести черновик в редактор' }).click();
  await expect(page.getByLabel('Название')).toHaveValue('Черновик входа');
  await page.getByLabel('Название').fill('Редактируемый черновик');
  expect(writes).toHaveLength(0);
});

test('assistant review shows both case fragments and opens the cited revision', async ({
  page,
}) => {
  const { writes } = await fixture(page);
  await page.goto(`${base}/test-cases?mode=create`);
  await fillCase(page);
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click();
  await page.getByText('Проверка с помощником', { exact: true }).click();
  await page.getByRole('button', { name: 'Проверить сохранённый тест-кейс' }).click();
  const finding = page
    .locator('section')
    .filter({
      has: page.getByRole('heading', { name: 'Расхождение', exact: true }),
    })
    .last();
  await expect(finding.getByText('Рабочая область доступна.', { exact: true })).toBeVisible();
  await expect(
    finding.getByText('Открылась рабочая область.', { exact: true }).first(),
  ).toBeVisible();
  expect(writes).toHaveLength(1);
  await finding.getByRole('link', { name: 'Бета', exact: true }).click();
  await expect(page).toHaveURL(/\/test-cases\/source\?.*version=1.*start=2.*end=6/);
});

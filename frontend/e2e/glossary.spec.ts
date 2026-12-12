import { expect, type Page } from '@playwright/test';
import type { GlossaryCandidatePagesQuery, GlossaryFieldsFragment } from '../lib/generated';
import { mockBackend, test, waitForBackendResponse } from './backend';
import { openProjectMenu } from './layout-assertions';

const candidate = {
  abbreviation: 'ЭЦП',
  name: '',
  before: '😀 Запросить ',
  after: ' для подписания документа.',
  beforeTruncated: false,
  afterTruncated: false,
  sourceId: 'r1',
  sourceVersion: 3,
  start: 12,
  end: 15,
};
const pageInfo = { hasNextPage: false, endCursor: null };

type Finding = GlossaryCandidatePagesQuery['glossaryCandidatesConnection']['items'][number];
function finding(source = candidate, text = source.abbreviation): Finding {
  const occurrence = { ...source, id: source.sourceId, text };
  return {
    ...source,
    id: `group-${source.sourceId}`,
    kind: 'abbreviation',
    status: 'review',
    spelling: text,
    rule: '',
    relatedName: '',
    base: '',
    termId: '',
    termVersion: 0,
    occurrenceCount: 1,
    occurrences: [occurrence],
    pageInfo,
  };
}

const proposed = 'Подпись для подтверждения документа.\nСохраняет  исходный текст.';

const term: GlossaryFieldsFragment = {
  id: 'term',
  name: 'ЭЦП',
  definition: '',
  context: '',
  variants: [],
  version: 1,
  sourceId: '',
  sourceVersion: 0,
  createdAt: '',
  updatedAt: '',
};

async function visitGlossary(
  page: Page,
  results: string[],
  candidates = [finding()],
  terms: (typeof term)[] = [],
  archived = false,
) {
  const requests: unknown[] = [];
  const saves: unknown[] = [];
  const reviews: unknown[] = [];
  let release: (() => void) | undefined;
  await page.route('**/api/events', (route) =>
    route.fulfill({ contentType: 'text/event-stream', body: ': heartbeat\n\n' }),
  );
  mockBackend(async (route) => {
    const { operationName, variables } = route.payload;
    let data: unknown;
    switch (operationName) {
      case 'ProjectDetail':
        data = { project: { id: 'demo', name: 'Проект', goal: '', description: '', archived } };
        break;
      case 'GlossaryTermPages':
        data = { glossaryTermsConnection: { items: terms, pageInfo } };
        break;
      case 'GlossaryCandidatePages':
        data = {
          glossaryCandidatesConnection: {
            items: candidates.filter((item) =>
              variables.termId
                ? item.termId === variables.termId && item.status !== 'review'
                : item.status === 'review',
            ),
            pageInfo,
          },
        };
        break;
      case 'ReviewGlossaryForm':
        reviews.push(variables.input);
        data = { reviewGlossaryForm: { saved: true, fieldErrors: [] } };
        break;
      case 'SuggestGlossaryDefinition': {
        const status = results[requests.length];
        requests.push(variables.input);
        if (status === 'delayed')
          await new Promise<void>((resolve) => {
            release = resolve;
          });
        data = {
          suggestGlossaryDefinition: {
            status: status === 'delayed' ? 'suggested' : status,
            definition: ['suggested', 'delayed', 'hypothesis'].includes(status) ? proposed : null,
            fieldErrors: [],
          },
        };
        break;
      }
      case 'SaveTerm':
        saves.push(variables.input);
        data = {
          saveGlossaryTerm: {
            term: { ...variables.input, id: 'term', version: 1 },
            fieldErrors: [],
          },
        };
        break;
    }
    await route.fulfill({ json: { data } });
  });
  await page.goto('/projects/demo/glossary');
  return { requests, saves, reviews, release: () => release?.() };
}

test('opens a selected concept beside the glossary list and edits variants in table rows', async ({
  page,
}) => {
  const concept = {
    ...term,
    definition: 'Подпись для подтверждения документа.',
    context: 'Подписание договоров.',
    variants: [
      { text: 'Подпись', kind: 'synonym' },
      { text: 'Электронная подпись', kind: 'spelling' },
    ],
  };
  const { saves } = await visitGlossary(page, [], [], [concept]);
  const row = page.getByRole('button', { name: concept.name, exact: true });
  await expect(page.getByRole('heading', { name: concept.name, exact: true })).toHaveCount(0);
  await row.click();
  await expect(row).toHaveAttribute('aria-pressed', 'true');
  const detail = page.getByRole('article').filter({ hasText: concept.definition });
  await expect(detail.getByText(concept.context)).toBeVisible();
  await expect(detail.getByRole('cell', { name: 'Подпись', exact: true })).toBeVisible();
  expect((await detail.boundingBox())?.x).toBeGreaterThan((await row.boundingBox())?.x ?? 0);

  await detail.getByRole('button', { name: 'Изменить понятие' }).click();
  const dialog = page.getByRole('dialog', { name: 'Запись словаря' });
  const table = dialog.getByRole('table');
  await expect(table.getByRole('columnheader', { name: 'Вариант', exact: true })).toBeVisible();
  await expect(table.getByRole('columnheader', { name: 'Тип варианта' })).toBeVisible();
  const first = table.getByRole('row').nth(1);
  const second = table.getByRole('row').nth(2);
  await expect(first.getByRole('textbox', { name: /Вариант/ })).toHaveValue('Подпись');
  await first.getByRole('textbox', { name: /Вариант/ }).fill('ЦП');
  await first.getByRole('combobox', { name: /Тип варианта/ }).selectOption('abbreviation');
  await second.getByRole('button', { name: /Убрать вариант/ }).click();
  await dialog.getByRole('button', { name: 'Добавить вариант' }).click();
  await second.getByRole('textbox', { name: /Вариант/ }).fill('Цифровая подпись');
  await dialog.getByRole('button', { name: 'Подтвердить и сохранить' }).click();
  await expect(dialog).toHaveCount(0);
  expect(saves).toEqual([
    expect.objectContaining({
      id: term.id,
      version: term.version,
      variants: [
        { text: 'ЦП', kind: 'abbreviation' },
        { text: 'Цифровая подпись', kind: 'synonym' },
      ],
    }),
  ]);
});

test('keeps variant controls in view and returns focus to the concept list on a narrow screen', async ({
  page,
}) => {
  await page.setViewportSize({ width: 320, height: 760 });
  await visitGlossary(
    page,
    [],
    [],
    [{ ...term, variants: [{ text: 'Электронная цифровая подпись', kind: 'spelling' }] }],
  );
  const row = page.getByRole('button', { name: term.name, exact: true });
  await row.click();
  const details = page.getByRole('dialog', { name: term.name });
  await expect(details).toBeVisible();
  await details.getByRole('button', { name: 'Изменить понятие' }).click();
  const editor = page.getByRole('dialog', { name: 'Запись словаря' });
  const variant = editor.getByRole('row').nth(1);
  const name = variant.getByRole('textbox');
  const kind = variant.getByRole('combobox');
  const remove = variant.getByRole('button', { name: /Убрать вариант/ });
  await expect(name).toBeInViewport();
  await expect(kind).toBeInViewport();
  await expect(remove).toBeInViewport();
  const boxes = await Promise.all([name.boundingBox(), kind.boundingBox(), remove.boundingBox()]);
  expect(boxes.every((box) => box && box.x >= 0 && box.x + box.width <= 320)).toBe(true);
  expect(await editor.evaluate((el) => el.scrollWidth)).toBeLessThanOrEqual(
    await editor.evaluate((el) => el.clientWidth),
  );
  await page.keyboard.press('Escape');
  await expect(editor).toHaveCount(0);
  await expect(details).toBeVisible();
  await details.getByRole('button', { name: 'Назад к словарю' }).click();
  await expect(details).toBeHidden();
  await expect(row).toBeFocused();
});

async function openCandidate(page: Page, results = ['suggested']) {
  const operations = await visitGlossary(page, results);
  await page.getByRole('button', { name: /ЭЦП/ }).click();
  const dialog = page.getByRole('dialog');
  return {
    dialog,
    ...operations,
    generate: dialog.getByRole('button', { name: 'Сгенерировать определение' }),
    apply: dialog.getByRole('button', { name: 'Применить' }),
    definition: dialog.getByRole('textbox', { name: 'Определение', exact: true }),
    name: dialog.getByLabel('Название понятия'),
  };
}

test('a standalone candidate shows its source and a suggestion is applied and saved explicitly', async ({
  page,
}) => {
  const { dialog, requests, saves, generate, apply, definition, name, release } =
    await openCandidate(page, ['delayed', 'suggested']);
  await expect(dialog.locator('mark')).toHaveText(candidate.abbreviation);
  await expect(
    dialog.getByText(candidate.before + candidate.abbreviation + candidate.after),
  ).toBeVisible();
  await expect(name).toHaveValue('');
  await generate.click();
  await expect(generate).toBeDisabled();
  await expect.poll(() => requests.length).toBe(1);
  await definition.fill('Моя формулировка');
  release();
  await expect(dialog.getByText(proposed)).toBeVisible();
  await expect(definition).toHaveValue('Моя формулировка');
  expect(requests).toEqual([
    { projectId: 'demo', sourceId: 'r1', sourceVersion: 3, start: 12, end: 15, name: '' },
  ]);
  await apply.click();
  await expect(definition).toHaveValue(proposed);
  expect(saves).toEqual([]);
  await name.fill('Электронная подпись');
  await definition.fill('Проверенное определение');
  await generate.click();
  await expect(dialog.getByText('Предложение ИИ')).toBeVisible();
  await expect(definition).toHaveValue('Проверенное определение');
  expect(requests[1]).toEqual(expect.objectContaining({ name: 'Электронная подпись' }));
  expect(saves).toEqual([]);
  await dialog.getByRole('button', { name: 'Подтвердить и сохранить' }).click();
  await expect(dialog).toHaveCount(0);
  expect(saves).toEqual([
    expect.objectContaining({
      sourceId: 'r1',
      sourceVersion: 3,
      definition: 'Проверенное определение',
    }),
  ]);
});

test('changing the concept name ignores a late suggestion and failed generation preserves the draft', async ({
  page,
}) => {
  const { dialog, requests, saves, generate, apply, definition, name, release } =
    await openCandidate(page, ['delayed', 'insufficient', 'stale', 'unavailable']);
  await definition.fill('Черновик');
  await generate.click();
  await expect.poll(() => requests.length).toBe(1);
  await name.fill('Новое название');
  const oldResponse = waitForBackendResponse(
    ({ operationName }) => operationName === 'SuggestGlossaryDefinition',
  );
  release();
  await oldResponse;
  await expect(apply).toHaveCount(0);
  for (const message of [
    'Недостаточно контекста',
    'Источник изменился',
    'Не удалось предложить определение',
  ]) {
    await generate.click();
    await expect(dialog.getByText(message, { exact: false })).toBeVisible();
    await expect(definition).toHaveValue('Черновик');
    await expect(name).toHaveValue('Новое название');
    await expect(apply).toHaveCount(0);
  }
  expect(saves).toEqual([]);
});

test('copy writes the exact suggestion and leaves the draft and preview in place', async ({
  page,
  context,
}) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  const { dialog, definition, generate, apply, requests, saves } = await openCandidate(page);
  await definition.fill('Моя формулировка');
  await generate.click();
  await dialog.getByRole('button', { name: 'Скопировать' }).click();
  await expect(dialog.getByText('Определение скопировано.')).toBeVisible();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(proposed);
  await expect(definition).toHaveValue('Моя формулировка');
  await expect(apply).toBeVisible();
  expect(requests).toHaveLength(1);
  expect(saves).toEqual([]);
});

test('denied clipboard access selects only the definition for manual copying', async ({ page }) => {
  await page.addInitScript(() => {
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText: () => Promise.reject(new DOMException('Denied', 'NotAllowedError')) },
    });
  });
  const { dialog, definition, generate, apply, saves } = await openCandidate(page);
  await generate.click();
  await dialog.getByRole('button', { name: 'Скопировать' }).click();
  await expect(dialog.getByText('Скопируйте выделенный текст вручную.')).toBeVisible();
  expect(await page.evaluate(() => window.getSelection()?.toString())).toBe(proposed);
  await expect(definition).toHaveValue('');
  await expect(apply).toBeVisible();
  expect(saves).toEqual([]);
});

test('an unconfirmed meaning is labeled as a hypothesis and can be copied or applied explicitly', async ({
  page,
  context,
}) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  const { dialog, definition, generate, apply, saves } = await openCandidate(page, ['hypothesis']);
  await definition.fill('Черновик');
  await generate.click();
  await expect(dialog.getByText('Гипотеза ИИ', { exact: true })).toBeVisible();
  await expect(dialog.getByText('Источник не подтверждает это значение.')).toBeVisible();
  await dialog.getByRole('button', { name: 'Скопировать' }).click();
  await expect(dialog.getByText('Определение скопировано.')).toBeVisible();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(proposed);
  await expect(definition).toHaveValue('Черновик');
  await apply.click();
  await expect(definition).toHaveValue(proposed);
  expect(saves).toEqual([]);
});

for (const theme of ['light', 'dark']) {
  test(`wrapped candidate excerpts fade only where the source continues in the ${theme} theme`, async ({
    page,
  }) => {
    await page.setViewportSize({ width: 360, height: 800 });
    const before = `${'𐐨'.repeat(59)} `;
    const after = ` ${'я'.repeat(59)}`;
    const candidates = [
      [false, false],
      [true, false],
      [false, true],
      [true, true],
    ].map(([beforeTruncated, afterTruncated], i) => {
      const start = beforeTruncated ? 61 : 60;
      return {
        ...candidate,
        sourceId: `r${i}`,
        before,
        after,
        start,
        end: start + 3,
        beforeTruncated,
        afterTruncated,
      };
    });
    await visitGlossary(
      page,
      [],
      candidates.map((source) => finding(source)),
    );
    if (theme === 'light') {
      await openProjectMenu(page);
      await page.getByRole('button', { name: 'Тёмная тема' }).click();
    }
    await expect(page.locator('html')).toHaveCSS('color-scheme', theme);
    for (const c of candidates) {
      const card = page
        .getByRole('article')
        .filter({ has: page.locator(`a[href*="requirement=${c.sourceId}"]`) });
      const excerpt = card.locator('p');
      await expect(excerpt).toHaveText(c.before + c.abbreviation + c.after);
      const mark = excerpt.locator('mark');
      await expect(mark).toHaveText(c.abbreviation);
      const beforeSpan = excerpt.locator('span').first();
      const afterSpan = excerpt.locator('span').last();
      for (const [side, clipped, gradient] of [
        [beforeSpan, c.beforeTruncated, /linear-gradient\((?:to right|90deg),/],
        [afterSpan, c.afterTruncated, /linear-gradient\((?:to left|270deg|-90deg),/],
      ] as const) {
        await expect(side).toHaveCSS('mask-image', clipped ? gradient : 'none');
        await expect(side).toHaveCSS('box-decoration-break', 'slice');
        expect(await side.evaluate((el) => el.getClientRects().length)).toBeGreaterThan(1);
      }
      await expect(mark).toHaveCSS('mask-image', 'none');
      const link = card.getByRole('link', { name: 'Открыть в тексте' });
      await link.focus();
      await expect(link).toBeFocused();
      await expect(link).toHaveAttribute(
        'href',
        `/projects/demo/requirements?requirement=${c.sourceId}&version=3&start=${c.start}&end=${c.end}#requirement-${c.sourceId}`,
      );
      expect(
        await excerpt.evaluate((el) => {
          const selection = window.getSelection();
          selection?.selectAllChildren(el);
          return selection?.toString();
        }),
      ).toBe(c.before + c.abbreviation + c.after);
      await card.getByRole('button', { name: c.abbreviation, exact: true }).click();
      const dialog = page.getByRole('dialog');
      const quote = dialog.locator('blockquote');
      await expect(quote).toHaveText(c.before + c.abbreviation + c.after);
      await expect(quote.locator('mark')).toHaveCSS('mask-image', 'none');
      await expect(quote.locator('span').first()).toHaveCSS(
        'mask-image',
        await beforeSpan.evaluate((el) => getComputedStyle(el).maskImage),
      );
      await expect(quote.locator('span').last()).toHaveCSS(
        'mask-image',
        await afterSpan.evaluate((el) => getComputedStyle(el).maskImage),
      );
      await dialog.getByRole('button', { name: 'Отмена' }).click();
    }
  });

  test(`glossary deletion and its confirmation share a destructive treatment in the ${theme} theme`, async ({
    page,
  }) => {
    await visitGlossary(page, [], [], [term]);
    if (theme === 'light') await page.getByRole('button', { name: 'Тёмная тема' }).click();
    await expect(page.locator('html')).toHaveCSS('color-scheme', theme);
    await page.getByRole('button', { name: term.name, exact: true }).click();
    const remove = page.getByRole('button', { name: 'Удалить', exact: true });
    const mentions = page.getByRole('button', { name: 'Где упоминается' });
    const neutralColor = await mentions.evaluate((el) => getComputedStyle(el).color);
    const dangerColor = await remove.evaluate((el) => getComputedStyle(el).color);
    expect(dangerColor).not.toBe(neutralColor);
    const dangerBorder = `1px solid ${dangerColor}`;
    await expect(remove).toHaveCSS('border', dangerBorder);
    await remove.click();
    const confirm = page.getByRole('button', { name: 'Подтвердить удаление' });
    await expect(confirm).toHaveCSS('color', dangerColor);
    await expect(confirm).toHaveCSS('border', dangerBorder);
    const cancel = page.getByRole('button', { name: 'Отмена' });
    await expect(cancel).toHaveCSS('color', neutralColor);
    await expect(cancel).toBeFocused();
    await cancel.click();
    await expect(confirm).toHaveCount(0);
  });
}

test('scrolling inside the mentions dialog loads the next cursor without moving the page', async ({
  page,
}) => {
  await page.setViewportSize({ width: 900, height: 480 });
  await visitGlossary(page, [], [], [term]);
  const cursors: Array<string | null> = [];
  mockBackend(async (route) => {
    const { operationName, variables } = route.payload;
    if (operationName === 'GlossaryMentions') {
      cursors.push(variables.after ?? null);
      const start = variables.after ? 20 : 0;
      const items = Array.from({ length: start === 0 ? 20 : 1 }, (_, i) => ({
        id: `r${start + i}`,
        text: `Упоминание ${start + i}`,
        version: 1,
      }));
      await route.fulfill({
        json: {
          data: {
            glossaryMentions: {
              items,
              pageInfo: { endCursor: start === 0 ? 'after-20' : null, hasNextPage: start === 0 },
            },
          },
        },
      });
    } else await route.fallback();
  });
  await page.goto('/projects/demo/glossary?listMode=pages&page=2');
  await page.getByRole('button', { name: term.name, exact: true }).click();
  await page.getByRole('button', { name: 'Где упоминается' }).click();
  const dialog = page.getByRole('dialog', { name: /Упоминания понятия/ });
  await expect(dialog.getByRole('link', { name: 'Упоминание 0', exact: true })).toBeVisible();
  expect(cursors).toEqual([null]);
  const pageOffset = await page.evaluate(() => window.scrollY);
  await expect
    .poll(async () => {
      await dialog.evaluate((el) => el.scrollTo(0, el.scrollHeight));
      return cursors;
    })
    .toEqual([null, 'after-20']);
  await expect(dialog.getByRole('link', { name: 'Упоминание 20' })).toHaveAttribute(
    'href',
    /requirement=r20/,
  );
  await expect(dialog.getByRole('button', { name: 'Загрузить ещё' })).toHaveCount(0);
  expect(await page.evaluate(() => window.scrollY)).toBe(pageOffset);
});

test('grouped abbreviations preserve each source for navigation, drafting and pagination', async ({
  page,
}) => {
  const item = finding();
  const occurrences = Array.from({ length: 21 }, (_, i) => ({
    ...item.occurrences[0],
    before: `Источник ${i + 1}. `,
    sourceId: `r${i + 1}`,
    sourceVersion: i + 1,
    start: 12 + i,
    end: 15 + i,
    id: `occurrence-${i}`,
  }));
  item.occurrences = occurrences.slice(0, 20);
  item.occurrenceCount = occurrences.length;
  item.pageInfo = { hasNextPage: true, endCursor: 'after-20' };
  const { requests, saves } = await visitGlossary(page, ['suggested'], [item]);
  const pages: unknown[] = [];
  mockBackend(async (route) => {
    const { operationName, variables } = route.payload;
    if (operationName !== 'GlossaryOccurrencePages') return route.fallback();
    pages.push(variables);
    await route.fulfill({
      json: { data: { glossaryOccurrences: { items: occurrences.slice(20), pageInfo } } },
    });
  });
  const group = page.getByRole('article');
  await expect(group.getByText('Упоминаний: 21')).toBeVisible();
  await expect(group.getByRole('button', { name: 'ЭЦП', exact: true })).toHaveCount(1);
  await group.getByText('Другие упоминания').click();
  await expect(group.getByRole('link').nth(1)).toHaveAttribute(
    'href',
    '/projects/demo/requirements?requirement=r2&version=2&start=13&end=16#requirement-r2',
  );
  const choose = group.getByRole('button', { name: 'Выбрать это упоминание' }).first();
  await expect(choose).toHaveAccessibleDescription(/Источник 2. ЭЦП/);
  await choose.click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.locator('blockquote')).toContainText('Источник 2. ЭЦП');
  await dialog.getByRole('button', { name: 'Сгенерировать определение' }).click();
  await expect(dialog.getByText(proposed)).toBeVisible();
  expect(requests).toEqual([
    { projectId: 'demo', sourceId: 'r2', sourceVersion: 2, start: 13, end: 16, name: '' },
  ]);
  await dialog.getByLabel('Название понятия').fill('Подпись');
  await dialog.getByRole('button', { name: 'Подтвердить и сохранить' }).click();
  await expect(dialog).toHaveCount(0);
  expect(saves).toEqual([expect.objectContaining({ sourceId: 'r2', sourceVersion: 2 })]);
  await expect(group.getByRole('button', { name: 'Загрузить ещё' })).toBeVisible();
  await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
  await expect(group.getByText('Источник 21. ЭЦП', { exact: false })).toBeVisible();
  expect(pages).toEqual([{ projectId: 'demo', findingId: item.id, after: 'after-20' }]);
});

const concept = { ...term, name: 'Пользователь', version: 5 };
function form(spelling: string, rule: string, status = 'review', target = concept) {
  const item = finding(
    {
      ...candidate,
      abbreviation: '',
      name: target.name,
      before: 'Проверить ',
      after: '.',
      start: 10,
      end: 10 + spelling.length,
    },
    spelling,
  );
  return {
    ...item,
    id: `${target.id}-${spelling}`,
    kind: 'form',
    termId: target.id,
    termVersion: target.version,
    base: target.name,
    relatedName: rule === 'suffix' ? 'пользовательница' : '',
    rule,
    status,
  };
}

test('spelling decisions separate automatic forms from candidates and can be reset', async ({
  page,
}) => {
  const automatic = form('пользователя', 'declension', 'automatic');
  const disputed = form('пользовательнице', 'suffix');
  const { reviews } = await visitGlossary(page, [], [automatic, disputed], [concept]);
  await expect(page.getByText('пользовательнице', { exact: true }).first()).toBeVisible();
  await expect(page.getByText('пользователя', { exact: true })).toHaveCount(0);
  await page.getByRole('button', { name: concept.name, exact: true }).click();
  const forms = page.getByRole('region', { name: 'Формы из требований' });
  await expect(forms.getByText('Добавлено автоматически')).toBeVisible();
  await expect(forms.locator('mark')).toHaveText('пользователя');
  await expect(forms.getByRole('table')).toHaveCount(0);
  expect(reviews).toEqual([]);
  const target = { projectId: 'demo', termId: concept.id, termVersion: concept.version };
  automatic.status = 'excluded';
  await forms.getByRole('button', { name: 'Исключить форму' }).click();
  await expect(forms.getByText('Исключено')).toBeVisible();
  automatic.status = 'automatic';
  await forms.getByRole('button', { name: 'Сбросить решение о форме' }).click();
  await expect(forms.getByText('Добавлено автоматически')).toBeVisible();
  disputed.status = 'accepted';
  await page
    .locator('#glossary-candidates')
    .getByRole('button', { name: 'Привязать формы слова «пользовательница»' })
    .click();
  await expect(forms.getByText('Подтверждено вручную')).toBeVisible();
  expect(reviews).toEqual([
    { ...target, findingId: automatic.id, action: 'exclude' },
    { ...target, findingId: automatic.id, action: 'reset' },
    { ...target, findingId: disputed.id, action: 'accept' },
  ]);
});

test('ambiguous forms require a specific concept and occurrence and expose server conflicts', async ({
  page,
}) => {
  const base = { ...concept, name: 'Сталь' };
  const other = { ...concept, name: 'Стать', id: 'another' };
  const item = form('стали', 'ambiguous', 'review', other);
  const second = {
    ...item.occurrences[0],
    id: 'second',
    start: 21,
    end: 26,
    before: 'Предоставить ',
  };
  item.occurrences.push(second);
  item.occurrenceCount = 2;
  const { reviews } = await visitGlossary(
    page,
    [],
    [form('стали', 'ambiguous', 'review', base), item],
    [base, other],
  );
  const group = page.getByRole('article').filter({ hasText: '«Стать»' });
  await expect(group.getByText(/нескольким понятиям/)).toBeVisible();
  await expect(page.getByRole('button', { name: 'Подтвердить форму' })).toHaveCount(0);
  await group.getByText('Другие упоминания').click();
  let conflict = true;
  mockBackend(async (route) => {
    if (route.payload.operationName !== 'ReviewGlossaryForm' || !conflict) return route.fallback();
    conflict = false;
    await route.fulfill({
      json: {
        data: {
          reviewGlossaryForm: {
            saved: false,
            fieldErrors: [
              { path: ['start'], code: 'conflict', messageKey: 'validation.conflict', params: [] },
            ],
          },
        },
      },
    });
  });
  const accept = group.getByRole('button', { name: 'Подтвердить здесь' }).last();
  await expect(accept).toHaveAccessibleDescription(/«Стать».*Предоставить стали/);
  await accept.click();
  await expect(group.getByRole('alert')).toContainText('Требование изменилось');
  await accept.click();
  const scope = {
    projectId: 'demo',
    findingId: item.id,
    termId: other.id,
    termVersion: other.version,
    sourceId: second.sourceId,
    sourceVersion: second.sourceVersion,
    start: second.start,
    end: second.end,
  };
  await expect.poll(() => reviews).toEqual([{ ...scope, action: 'accept' }]);
});

test('read-only glossary retains source links and hides form decisions', async ({ page }) => {
  await visitGlossary(
    page,
    [],
    [form('пользователя', 'declension', 'automatic'), form('пользовательнице', 'suffix')],
    [concept],
    true,
  );
  await page.getByRole('button', { name: concept.name, exact: true }).click();
  await expect(page.getByRole('link', { name: 'Открыть в тексте' })).toHaveCount(2);
  await expect(
    page.getByRole('button', {
      name: /Подтвердить форму|Исключить форму|Привязать формы|Исключить формы/,
    }),
  ).toHaveCount(0);
});

test('narrow concept details keep the occurrence scope on reset and fit long role labels', async ({
  page,
}) => {
  await page.setViewportSize({ width: 320, height: 720 });
  await page.addInitScript(() => localStorage.setItem('project-creator-locale', 'en'));
  const disputed = form('пользователя', 'ambiguous', 'excluded');
  const role = form('пользовательницами', 'suffix', 'accepted');
  const { reviews } = await visitGlossary(page, [], [disputed, role], [concept]);
  await page.getByRole('button', { name: concept.name, exact: true }).click();
  const dialog = page.getByRole('dialog', { name: concept.name });
  await expect(
    dialog.getByRole('button', { name: 'Reset decision for all forms of “пользовательница”' }),
  ).toBeVisible();
  expect(await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
  await dialog.getByRole('button', { name: 'Reset decision here' }).click();
  await expect
    .poll(() => reviews)
    .toEqual([
      {
        projectId: 'demo',
        termId: concept.id,
        termVersion: concept.version,
        findingId: disputed.id,
        action: 'reset',
        sourceId: disputed.sourceId,
        sourceVersion: disputed.sourceVersion,
        start: disputed.start,
        end: disputed.end,
      },
    ]);
});

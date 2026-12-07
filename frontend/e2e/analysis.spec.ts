import { type BrowserContext, expect, type Locator, type Page, test } from '@playwright/test';
import { expectLayout, layoutCases, openProjectMenu, setLayout } from './layout-assertions';

test.afterEach(async ({ page }, testInfo) => {
  if (testInfo.status === 'passed') await expectLayout(page);
});

let fixtureRevision = 0;

const sources = [
  { id: 'left', version: 1, text: 'Оплата разрешена только картой.' },
  { id: 'right', version: 2, text: 'Оплата разрешена только наличными.' },
];
const finding = {
  leftId: 'left',
  rightId: 'right',
  leftVersion: 1,
  rightVersion: 2,
  verdict: 'collision',
  explanation: 'Для одной оплаты указаны взаимоисключающие способы.',
};
const candidate = (id: string, position: number, status: string, verdict = '') => ({
  id,
  position,
  status,
  left: sources[0],
  right: sources[1],
  verdict,
  explanation: verdict ? finding.explanation : '',
  errorCode: '',
  selectionReasons: ['semantic_similarity'],
  similarityScore: 0.8,
  resultOrigin: 'model',
  reusedFrom: '',
  checkedAt: 'now',
  generatorProfile: 'g',
  detailsVersion: `details-${id}`,
  isExactDuplicate: false,
});
const complete = (overrides: Record<string, unknown> = {}) => {
  fixtureRevision++;
  const pairs = (overrides.pairs ||
    ((overrides.findings as unknown[] | undefined)?.length === 0
      ? []
      : [candidate('legacy-0', 0, 'completed', 'collision')])) as ReturnType<typeof candidate>[];
  const count = (status: string, verdict = '') =>
    pairs.filter((pair) => pair.status === status && (!verdict || pair.verdict === verdict)).length;
  return {
    mode: 'related',
    similarityThreshold: 0.65,
    selectionProfile: 'related-v1',
    possiblePairs: 10,
    notSelectedPairs: 9,
    duplicatePairs: count('completed', 'duplicate'),
    id: 'run-1',
    projectId: 'demo',
    revision: String(fixtureRevision),
    status: 'completed',
    outcome: 'possible_collision',
    errorCode: '',
    reasonCode: '',
    missingRequirementIds: [],
    createdAt: new Date(Date.UTC(2026, 0, 1) + fixtureRevision).toISOString(),
    completedAt: 'now',
    stale: false,
    generatorProfile: 'g',
    generatorProvenance: '{"adapter":"fake","model":"test","digest":"abc"}',
    embeddingProfile: 'e',
    stage: 'finished',
    totalPairs: 1,
    processedPairs: 1,
    activePairId: '',
    sources,
    findings: [finding],
    reusedPairs: 0,
    newPairs: count('completed'),
    completedPairs: count('completed'),
    pendingPairs: count('pending'),
    runningPairs: count('running'),
    failedPairs: count('failed'),
    collisionPairs: count('completed', 'collision'),
    compatiblePairs: count('completed', 'compatible'),
    insufficientPairs: count('completed', 'insufficient'),
    ...overrides,
    pairs,
  };
};
function pairPage(run: ReturnType<typeof complete> | null, variables: Record<string, unknown>) {
  return (run?.pairs || [])
    .filter(
      (pair) =>
        (variables.status === 'pending'
          ? pair.status === 'pending' || pair.status === 'running'
          : !variables.status || pair.status === variables.status) &&
        (!variables.verdict || pair.verdict === variables.verdict),
    )
    .slice(Number(variables.offset), Number(variables.offset) + Number(variables.limit));
}
function pairDetail(run: ReturnType<typeof complete> | null, pairId: unknown) {
  return run?.pairs.find((pair) => pair.id === pairId) || null;
}
function pairConnection(
  run: ReturnType<typeof complete> | null,
  variables: Record<string, unknown>,
) {
  const rows = run?.pairs || [];
  const filtered = rows.filter(
    (pair) =>
      (variables.status === 'pending'
        ? pair.status === 'pending' || pair.status === 'running'
        : !variables.status || pair.status === variables.status) &&
      (!variables.verdict || pair.verdict === variables.verdict),
  );
  const offset = variables.after ? Number(String(variables.after).replace('cursor-', '')) : 0;
  const batch = filtered.slice(offset, offset + Number(variables.first ?? 40));
  return {
    edges: batch.map((node, index) => ({ cursor: `cursor-${offset + index + 1}`, node })),
    pageInfo: {
      endCursor: batch.length ? `cursor-${offset + batch.length}` : null,
      hasNextPage: offset + batch.length < filtered.length,
    },
    totalCount: filtered.length,
  };
}
function requirementConnection<T extends { id: string }>(
  rows: T[],
  variables: Record<string, unknown>,
) {
  const offset = variables.after ? Number(String(variables.after).replace('cursor-', '')) : 0;
  const batch = rows.slice(offset, offset + Number(variables.first ?? 40));
  return {
    edges: batch.map((node, index) => ({ cursor: `cursor-${offset + index + 1}`, node })),
    pageInfo: {
      endCursor: batch.length ? `cursor-${offset + batch.length}` : null,
      hasNextPage: offset + batch.length < rows.length,
    },
    totalCount: rows.length,
  };
}
async function fixture(
  page: Page,
  initial: unknown = null,
  onStart?: () => unknown,
  onCancel?: () => Promise<unknown>,
  onReplace?: (variables: Record<string, unknown>) => unknown,
) {
  let latest = initial as ReturnType<typeof complete> | null,
    calls = 0;
  await page.route('**/api/events', (route) =>
    route.fulfill({ status: 200, contentType: 'text/event-stream', body: ': heartbeat\n\n' }),
  );
  await page.route('**/api/graphql', async (route) => {
    const { query, variables } = route.request().postDataJSON();
    let data: unknown;
    if (query.includes('requirementIdentifiers(')) data = { requirementIdentifiers: [] };
    else if (query.includes('replaceProjectAnalysis(')) {
      latest = (onReplace ? onReplace(variables) : complete()) as ReturnType<typeof complete>;
      data = { replaceProjectAnalysis: latest };
    } else if (query.includes('startProjectAnalysis(')) {
      calls++;
      latest = (onStart ? onStart() : complete()) as ReturnType<typeof complete>;
      data = { startProjectAnalysis: latest };
    } else if (query.includes('cancelProjectAnalysis(')) {
      expect(variables).toEqual({ projectId: 'demo', analysisId: latest?.id });
      latest = (await onCancel?.()) as ReturnType<typeof complete>;
      data = { cancelProjectAnalysis: latest };
    } else if (query.includes('analysisHistory('))
      data = { analysisHistory: latest ? [latest] : [] };
    else if (query.includes('analysisPairsConnection('))
      data = { analysisPairsConnection: pairConnection(latest, variables) };
    else if (query.includes('analysisPair('))
      data = { analysisPair: latest?.pairs.find((pair) => pair.id === variables.pairId) || null };
    else if (query.includes('analysisPairs('))
      data = { analysisPairs: pairPage(latest, variables) };
    else if (
      query.includes('projectAnalysisSummary(') ||
      query.includes('analysisRunMetadata(') ||
      query.includes('projectAnalysis(')
    )
      data = { projectAnalysis: latest };
    else if (query.includes('requirementIndex(')) data = { requirementIndex: [] };
    else if (query.includes('requirementsConnection('))
      data = {
        requirementsConnection: requirementConnection(
          sources.map((source) => ({
            ...source,
            projectId: 'demo',
            createdAt: 'now',
            updatedAt: 'now',
          })),
          variables,
        ),
      };
    else if (query.includes('requirements('))
      data = {
        requirements: sources.map((source) => ({
          ...source,
          projectId: 'demo',
          createdAt: 'now',
          updatedAt: 'now',
        })),
      };
    else
      data = {
        analysisDefaultThreshold: 0.65,
        project: {
          id: 'demo',
          name: 'Анализ проекта',
          goal: 'G',
          description: '',
          createdAt: 'now',
          updatedAt: 'now',
        },
      };
    await route.fulfill({ json: { data } });
  });
  return () => calls;
}
async function expandGroup(group: Locator) {
  if ((await group.getAttribute('open')) === null) await group.locator('summary').click();
}
async function expandPair(group: Locator, index = 0) {
  const article = group.getByRole('article').nth(index);
  const details = article.locator('details').first();
  if ((await details.getAttribute('open')) === null) await details.locator('summary').click();
  return article;
}
test('analysis runs only after explicit action and shows versioned sources', async ({ page }) => {
  const calls = await fixture(page);
  await page.goto('/projects/demo/analysis');
  await expect(page.getByRole('heading', { name: 'Анализ возможных коллизий' })).toBeVisible();
  expect(calls()).toBe(0);
  await page.getByRole('button', { name: 'Проверить требования', exact: true }).click();
  await expect(page.getByText('Возможная коллизия найдена', { exact: true })).toBeVisible();
  expect(calls()).toBe(1);
  const analysis = page.getByRole('region', { name: 'Анализ возможных коллизий' });
  const collision = analysis.getByRole('group', { name: /^Возможные противоречия/ });
  await expandGroup(collision);
  await expandPair(collision);
  await expect(
    page.getByText('Для одной оплаты указаны взаимоисключающие способы.', { exact: true }),
  ).toBeVisible();
  await expect(
    page.getByText('Отсутствие найденных коллизий не доказывает согласованность требований.'),
  ).toBeVisible();
  await expect(analysis.getByText('left · Версия 1', { exact: true })).toBeVisible();
  await expect(analysis.getByText('right · Версия 2', { exact: true })).toBeVisible();
  await analysis.getByRole('link', { name: 'Перейти к требованию' }).first().click();
  await expect(page).toHaveURL(/#requirement-left$/);
});
test('failed analysis can be retried and stale no-collision result is qualified', async ({
  page,
}) => {
  let attempt = 0;
  const calls = await fixture(page, null, () =>
    ++attempt === 1
      ? complete({
          status: 'failed',
          outcome: 'insufficient',
          errorCode: 'GENERATOR_FAILED',
          findings: [],
        })
      : complete({
          outcome: 'no_collisions_found',
          stale: true,
          findings: [],
          pairs: [candidate('safe-0', 0, 'completed', 'compatible')],
        }),
  );
  await page.goto('/projects/demo/analysis');
  await page.getByRole('button', { name: 'Проверить требования', exact: true }).click();
  await expect(
    page.getByText('Анализ остановлен. Готовые результаты сохранены.', { exact: true }),
  ).toBeVisible();
  await page.getByRole('button', { name: 'Начать новый анализ', exact: true }).click();
  await expect.poll(calls).toBe(2);
  await expect(
    page.getByText('В проверенных парах коллизий не найдено', { exact: true }),
  ).toBeVisible();
  await expect(
    page.getByText(
      'Результат устарел: требования или профиль модели изменились. Повторите анализ.',
      { exact: true },
    ),
  ).toBeVisible();
  const compatible = analysisRegion(page).getByRole('group', {
    name: /^Противоречий не обнаружено/,
  });
  await expandGroup(compatible);
  const pair = await expandPair(compatible);
  await expect(pair.getByText('left · Версия 1', { exact: true })).toBeVisible();
  await expect(pair.getByText('right · Версия 2', { exact: true })).toBeVisible();
});

test('a late metadata response cannot replace an explicitly started run', async ({ page }) => {
  let releaseMetadata!: () => void, releaseStart!: () => void;
  const metadata = new Promise<void>((resolve) => (releaseMetadata = resolve));
  const start = new Promise<void>((resolve) => (releaseStart = resolve));
  let first = true;
  await page.route('**/api/events', (route) =>
    route.fulfill({ status: 200, contentType: 'text/event-stream', body: ': heartbeat\n\n' }),
  );
  await page.route('**/api/graphql', async (route) => {
    const { query, variables } = route.request().postDataJSON();
    let data: unknown;
    if (query.includes('startProjectAnalysis(')) {
      await start;
      data = { startProjectAnalysis: complete() };
    } else if (query.includes('analysisHistory(')) data = { analysisHistory: [] };
    else if (query.includes('analysisPairsConnection('))
      data = { analysisPairsConnection: pairConnection(complete(), variables) };
    else if (query.includes('analysisPair('))
      data = { analysisPair: pairDetail(complete(), variables.pairId) };
    else if (query.includes('analysisPairs('))
      data = { analysisPairs: pairPage(complete(), variables) };
    else if (
      query.includes('projectAnalysisSummary(') ||
      query.includes('analysisRunMetadata(') ||
      query.includes('projectAnalysis(')
    ) {
      if (first) {
        first = false;
        await metadata;
        data = { projectAnalysis: null };
      } else data = { projectAnalysis: complete() };
    } else if (query.includes('requirementIndex(')) data = { requirementIndex: [] };
    else if (query.includes('requirements(')) data = { requirements: [] };
    else
      data = {
        analysisDefaultThreshold: 0.65,
        project: {
          id: 'demo',
          name: 'Metadata race',
          goal: 'G',
          description: '',
          createdAt: 'now',
          updatedAt: 'now',
        },
      };
    await route.fulfill({ json: { data } });
  });
  await page.goto('/projects/demo/analysis');
  await page.getByRole('button', { name: 'Проверить требования', exact: true }).click();
  await expect(
    page.getByRole('button', { name: 'Выполняется анализ…', exact: true }),
  ).toBeDisabled();
  await expect(page.getByText('Анализ выполняется', { exact: true })).toBeVisible();
  releaseStart();
  await expect(page.getByText('Возможная коллизия найдена', { exact: true })).toBeVisible();
  releaseMetadata();
  await page.evaluate(
    () =>
      new Promise<void>((resolve) =>
        requestAnimationFrame(() => requestAnimationFrame(() => resolve())),
      ),
  );
  await expect(page.getByText('Возможная коллизия найдена', { exact: true })).toBeVisible();
});

test('persisted running analysis refreshes status without starting another run', async ({
  page,
  context,
}) => {
  const live = await liveFixture(
    context,
    complete({ status: 'running', outcome: '', findings: [] }),
  );
  await page.goto('/projects/demo/analysis');
  await expect(page.getByText('Анализ выполняется', { exact: true })).toBeVisible();
  expect(live.stats().starts).toBe(0);
  live.set(complete());
  await page.getByRole('button', { name: 'Обновить статус', exact: true }).click();
  expect(live.stats().starts).toBe(0);
  await expect(page.getByText('Возможная коллизия найдена', { exact: true })).toBeVisible();
});

test('invalidation refreshes a completed result to stale without rerunning the model', async ({
  page,
}) => {
  let release!: () => void;
  const event = new Promise<void>((resolve) => (release = resolve));
  let current = complete();
  let calls = 0;
  await page.route('**/api/events', async (route) => {
    await event;
    await route.fulfill({
      status: 200,
      contentType: 'text/event-stream',
      body: 'id: changed\nevent: cache.invalidate\ndata: {"schemaVersion":1,"keys":["project:demo:requirements"]}\n\n',
    });
  });
  await page.route('**/api/graphql', async (route) => {
    const { query, variables } = route.request().postDataJSON();
    let data: unknown;
    if (query.includes('startProjectAnalysis(')) {
      calls++;
      data = { startProjectAnalysis: current };
    } else if (query.includes('analysisHistory('))
      data = { analysisHistory: current ? [current] : [] };
    else if (query.includes('analysisPairsConnection('))
      data = { analysisPairsConnection: pairConnection(current, variables) };
    else if (query.includes('analysisPair('))
      data = { analysisPair: pairDetail(current, variables.pairId) };
    else if (query.includes('analysisPairs('))
      data = { analysisPairs: pairPage(current, variables) };
    else if (
      query.includes('projectAnalysisSummary(') ||
      query.includes('analysisRunMetadata(') ||
      query.includes('projectAnalysis(')
    )
      data = { projectAnalysis: current };
    else if (query.includes('requirementIndex(')) data = { requirementIndex: [] };
    else if (query.includes('requirementsConnection('))
      data = { requirementsConnection: requirementConnection([], variables) };
    else if (query.includes('requirements(')) data = { requirements: [] };
    else
      data = {
        analysisDefaultThreshold: 0.65,
        project: {
          id: 'demo',
          name: 'Source change',
          goal: 'G',
          description: '',
          createdAt: 'now',
          updatedAt: 'now',
        },
      };
    await route.fulfill({ json: { data } });
  });
  await page.goto('/projects/demo/analysis');
  await expect(page.getByText('Возможная коллизия найдена', { exact: true })).toBeVisible();
  current = complete({ stale: true });
  release();
  await expect(
    page.getByText(
      'Результат устарел: требования или профиль модели изменились. Повторите анализ.',
      { exact: true },
    ),
  ).toBeVisible();
  expect(calls).toBe(0);
});

test('incomplete index has a specific explanation and source links', async ({ page }) => {
  await fixture(
    page,
    complete({
      outcome: 'insufficient',
      reasonCode: 'INDEX_INCOMPLETE',
      missingRequirementIds: ['right'],
      findings: [],
    }),
  );
  await page.goto('/projects/demo/analysis');
  const analysis = page.getByRole('region', { name: 'Анализ возможных коллизий' });
  await expect(
    analysis.getByText(
      'Не все требования проиндексированы. Проиндексируйте актуальные версии требований и повторите анализ.',
      { exact: true },
    ),
  ).toBeVisible();
  const missing = analysis.getByRole('group', { name: 'Требуют индексации: 1' });
  await missing.getByRole('link', { name: 'right' }).click();
  await expect(page).toHaveURL(/#requirement-right$/);
});

test('model insufficient conditions is distinct from missing index', async ({ page }) => {
  await fixture(
    page,
    complete({
      outcome: 'insufficient',
      reasonCode: 'MODEL_INSUFFICIENT',
      missingRequirementIds: [],
      findings: [],
    }),
  );
  await page.goto('/projects/demo/analysis');
  const analysis = page.getByRole('region', { name: 'Анализ возможных коллизий' });
  await expect(
    analysis.getByText(
      'В требованиях недостаточно условий для сравнения. Уточните их с учётом объяснения модели.',
      { exact: true },
    ),
  ).toBeVisible();
  await expect(
    analysis.getByText('Не все требования проиндексированы.', { exact: false }),
  ).toHaveCount(0);
});

async function liveFixture(
  context: BrowserContext,
  initial: ReturnType<typeof complete> | null,
  onStart?: () => ReturnType<typeof complete>,
) {
  let current = initial,
    starts = 0,
    retries = 0,
    denied = false;
  const waiting = new Map<number, (body: string) => void>();
  const connections = new Map<Page, number>();
  let connection = 0;
  const operations: { name: string; variables: Record<string, unknown> }[] = [];
  await context.route('**/api/events', async (route) => {
    const id = ++connection;
    const page = route.request().frame().page();
    connections.set(page, (connections.get(page) || 0) + 1);
    const body = await new Promise<string>((resolve) => waiting.set(id, resolve));
    waiting.delete(id);
    await route.fulfill({ status: 200, contentType: 'text/event-stream', body }).catch(() => {});
  });
  await context.route('**/api/graphql', async (route) => {
    if (denied) {
      await route.fulfill({ status: 403, json: { error: 'forbidden' } });
      return;
    }
    const { query, variables } = route.request().postDataJSON();
    let data: unknown;
    if (query.includes('retryProjectAnalysis(')) {
      retries++;
      operations.push({ name: 'retry', variables });
      data = { retryProjectAnalysis: current };
    } else if (query.includes('startProjectAnalysis(')) {
      starts++;
      operations.push({ name: 'start', variables });
      if (onStart) current = onStart();
      data = { startProjectAnalysis: current };
    } else if (query.includes('analysisHistory('))
      data = { analysisHistory: current ? [current] : [] };
    else if (query.includes('analysisPairsConnection('))
      data = { analysisPairsConnection: pairConnection(current, variables) };
    else if (query.includes('analysisPair('))
      data = { analysisPair: pairDetail(current, variables.pairId) };
    else if (query.includes('analysisPairs('))
      data = { analysisPairs: pairPage(current, variables) };
    else if (
      query.includes('projectAnalysisSummary(') ||
      query.includes('analysisRunMetadata(') ||
      query.includes('projectAnalysis(')
    )
      data = { projectAnalysis: current };
    else if (query.includes('requirementIndex(')) data = { requirementIndex: [] };
    else if (query.includes('requirementsConnection('))
      data = {
        requirementsConnection: requirementConnection(
          sources.map((source) => ({
            ...source,
            projectId: 'demo',
            createdAt: 'now',
            updatedAt: 'now',
          })),
          variables,
        ),
      };
    else if (query.includes('requirements('))
      data = {
        requirements: sources.map((source) => ({
          ...source,
          projectId: 'demo',
          createdAt: 'now',
          updatedAt: 'now',
        })),
      };
    else
      data = {
        analysisDefaultThreshold: 0.65,
        project: {
          id: 'demo',
          name: 'Потоковый анализ',
          goal: 'G',
          description: '',
          createdAt: 'now',
          updatedAt: 'now',
        },
      };
    await route.fulfill({ json: { data } });
  });
  return {
    set(value: ReturnType<typeof complete>) {
      current = value;
    },
    deny() {
      denied = true;
    },
    stats() {
      return { starts, retries, operations, waiting: waiting.size };
    },
    connectionsFor(page: Page) {
      return connections.get(page) || 0;
    },
    send(id: string, reset = false, keys = ['project:demo:analysis']) {
      const body = `id: ${id}\nevent: ${reset ? 'cache.reset' : 'cache.invalidate'}\ndata: ${JSON.stringify({ schemaVersion: 1, keys })}\n\n`;
      for (const resolve of waiting.values()) resolve(body);
      waiting.clear();
    },
  };
}

const analysisRegion = (page: Page) =>
  page.getByRole('region', { name: 'Анализ возможных коллизий' });

const historyRegion = (page: Page) =>
  page.getByRole('region', { name: 'История запусков', exact: true });

test('preparation stages do not invent a total and candidates expose numeric progress', async ({
  page,
  context,
}) => {
  const live = await liveFixture(context, null, () =>
    complete({
      status: 'running',
      stage: 'checking_index',
      totalPairs: null,
      processedPairs: 0,
      outcome: '',
      findings: [],
      pairs: [],
    }),
  );
  const initialStatus = page.waitForResponse(
    (response) =>
      response.url().endsWith('/api/graphql') &&
      /projectAnalysisSummary\s*\(|analysisRunMetadata\s*\(|projectAnalysis\s*\(/.test(
        response.request().postDataJSON().query,
      ),
  );
  await page.goto('/projects/demo/analysis');
  expect((await (await initialStatus).json()).data.projectAnalysis).toBeNull();
  await expect(
    page.getByRole('button', { name: 'Проверить требования', exact: true }),
  ).toBeEnabled();
  await page.getByRole('button', { name: 'Проверить требования', exact: true }).click();
  const area = analysisRegion(page);
  await expect(area.getByText('Проверяем актуальность индекса…', { exact: true })).toBeVisible();
  await expect(area.getByText(/^Обработано \d+ из/)).toHaveCount(0);
  await expect.poll(() => live.stats().waiting).toBeGreaterThan(0);
  live.set(
    complete({
      status: 'running',
      stage: 'finding_pairs',
      totalPairs: null,
      processedPairs: 0,
      outcome: '',
      findings: [],
      pairs: [],
    }),
  );
  live.send('finding');
  await expect(area.getByText('Ищем пары для сравнения…', { exact: true })).toBeVisible();
  await expect(area.getByText(/^Обработано \d+ из/)).toHaveCount(0);
  await expect.poll(() => live.stats().waiting).toBeGreaterThan(0);
  live.set(
    complete({
      status: 'running',
      stage: 'comparing',
      totalPairs: 2,
      processedPairs: 0,
      activePairId: 'one',
      outcome: '',
      findings: [],
      pairs: [candidate('one', 0, 'running'), candidate('two', 1, 'pending')],
    }),
  );
  live.send('candidates');
  await expect(area.getByText('Обработано 0 из 2', { exact: true })).toBeVisible();
  await expect(area.getByText('На проверке: 2', { exact: true })).toBeVisible();
  const pendingGroup = area.getByRole('group', { name: /^На проверке/ });
  await expandGroup(pendingGroup);
  await expect(
    pendingGroup
      .getByRole('article', { name: 'Пара 1' })
      .getByText('Проверяется сейчас', { exact: true }),
  ).toBeVisible();
  await expect(
    area.getByRole('button', { name: 'Начать новый анализ', exact: true }),
  ).toBeDisabled();
  expect(live.stats().starts).toBe(1);
});

test('all verdict groups have counts and collapse without changing source snapshots', async ({
  page,
}) => {
  await fixture(
    page,
    complete({
      totalPairs: 5,
      processedPairs: 4,
      findings: [],
      pairs: [
        candidate('collision', 0, 'completed', 'collision'),
        candidate('compatible', 1, 'completed', 'compatible'),
        candidate('insufficient', 2, 'completed', 'insufficient'),
        candidate('pending', 3, 'pending'),
        { ...candidate('failed', 4, 'failed'), errorCode: 'GENERATION_FAILED' },
      ],
    }),
  );
  await page.goto('/projects/demo/analysis');
  const area = analysisRegion(page);
  for (const text of [
    'Возможные противоречия: 1',
    'Противоречий не обнаружено: 1',
    'Недостаточно данных / нужно уточнить условия: 1',
    'На проверке: 1',
    'Ошибки обработки: 1',
  ])
    await expect(area.getByText(text, { exact: true })).toBeVisible();
  const failed = area.getByRole('group', { name: /^Ошибки обработки/ });
  await expandGroup(failed);
  await expect(failed.getByText(/Причина неизвестна.*журналы службы модели/)).toBeVisible();
  const compatible = area.getByRole('group', { name: /^Противоречий не обнаружено(?:: \d+)?$/ });
  await expandGroup(compatible);
  await expandPair(compatible);
  await expect(compatible.getByText(finding.explanation, { exact: true })).toBeVisible();
  await expect(compatible.getByText('Не связаны требования', { exact: false })).toHaveCount(0);
  const collision = area.getByRole('group', { name: /^Возможные противоречия(?:: \d+)?$/ });
  await expandGroup(collision);
  await expandPair(collision);
  await expect(collision.getByText(sources[0].text, { exact: true })).toBeVisible();
  await collision.locator(':scope > summary').click();
  await expect(collision.getByRole('article')).not.toBeVisible();
  await collision.locator(':scope > summary').click();
  await expandPair(collision);
  await expect(collision.getByText('right · Версия 2', { exact: true })).toBeVisible();
  await collision.getByRole('link', { name: 'Перейти к требованию' }).last().click();
  await expect(page).toHaveURL(/#requirement-right$/);
});

test('model request errors explain why a run and its active pair failed', async ({ page }) => {
  await fixture(
    page,
    complete({
      status: 'failed',
      outcome: '',
      errorCode: 'PROVIDER_HTTP_401',
      totalPairs: 2,
      processedPairs: 1,
      pairs: [
        { ...candidate('failed', 0, 'failed'), errorCode: 'PROVIDER_HTTP_401' },
        { ...candidate('untouched', 1, 'failed'), errorCode: 'NOT_PROCESSED' },
      ],
    }),
  );
  await page.goto('/projects/demo/analysis');
  const area = analysisRegion(page);
  await expect(area.getByText(/HTTP 401.*данные для входа/)).toBeVisible();
  const failed = area.getByRole('group', { name: /^Ошибки обработки/ });
  await expandGroup(failed);
  await expect(failed.getByRole('article', { name: 'Пара 1' }).getByText(/HTTP 401/)).toBeVisible();
  await expect(
    failed.getByRole('article', { name: 'Пара 2' }).getByText(/Пара ещё не проверялась/),
  ).toBeVisible();
});

test('pair completion moves cards in two clients and progress survives reload and reconnect reset', async ({
  context,
}) => {
  const initial = complete({
    status: 'running',
    stage: 'comparing',
    outcome: '',
    findings: [],
    totalPairs: 2,
    processedPairs: 0,
    activePairId: 'one',
    pairs: [candidate('one', 0, 'running'), candidate('two', 1, 'pending')],
  });
  const live = await liveFixture(context, initial);
  const first = await context.newPage(),
    second = await context.newPage();
  await Promise.all([
    first.goto('/projects/demo/analysis'),
    second.goto('/projects/demo/analysis'),
  ]);
  for (const page of [first, second])
    await expect(analysisRegion(page).getByText('На проверке: 2', { exact: true })).toBeVisible();
  await expect.poll(() => live.stats().waiting).toBeGreaterThanOrEqual(2);
  live.set(
    complete({
      status: 'running',
      stage: 'comparing',
      outcome: '',
      findings: [finding],
      totalPairs: 2,
      processedPairs: 1,
      activePairId: 'two',
      pairs: [candidate('one', 0, 'completed', 'collision'), candidate('two', 1, 'running')],
    }),
  );
  live.send('pair-one');
  for (const page of [first, second]) {
    const area = analysisRegion(page);
    await expect(area.getByText('Обработано 1 из 2', { exact: true })).toBeVisible();
    await expect(area.getByText('Возможные противоречия: 1', { exact: true })).toBeVisible();
    await expect(area.getByText('На проверке: 1', { exact: true })).toBeVisible();
    const pending = area.getByRole('group', { name: /^На проверке/ });
    await expandGroup(pending);
    await expect(
      area
        .getByRole('group', { name: /^На проверке(?:: \d+)?$/ })
        .getByRole('article', { name: 'Пара 1', exact: true }),
    ).toHaveCount(0);
  }
  const priorConnections = live.connectionsFor(second);
  await second.reload();
  await expect(
    analysisRegion(second).getByText('Обработано 1 из 2', { exact: true }),
  ).toBeVisible();
  await expect.poll(() => live.connectionsFor(second)).toBeGreaterThan(priorConnections);
  await expect.poll(() => live.stats().waiting).toBeGreaterThanOrEqual(2);
  live.set(
    complete({
      totalPairs: 2,
      processedPairs: 2,
      activePairId: '',
      pairs: [
        candidate('one', 0, 'completed', 'collision'),
        candidate('two', 1, 'completed', 'compatible'),
      ],
    }),
  );
  live.send('after-reconnect', true);
  for (const page of [first, second]) {
    const area = analysisRegion(page);
    await expect(area.getByText('Обработано 2 из 2', { exact: true })).toBeVisible();
    await expect(area.getByText('Противоречий не обнаружено: 1', { exact: true })).toBeVisible();
    await expect(area.getByText('На проверке: 0', { exact: true })).toBeVisible();
    for (const name of [/^Возможные противоречия/, /^Противоречий не обнаружено/]) {
      const group = area.getByRole('group', { name });
      await expandGroup(group);
    }
    await expect(area.getByRole('article')).toHaveCount(2);
  }
  expect(live.stats().starts).toBe(0);
});

test('failed pair retry preserves completed cards and targets the same analysis', async ({
  page,
  context,
}) => {
  const done = candidate('done', 0, 'completed', 'collision');
  const failed = { ...candidate('failed', 1, 'failed'), errorCode: 'TIMEOUT' };
  const initial = complete({
    status: 'failed',
    errorCode: 'TIMEOUT',
    totalPairs: 2,
    processedPairs: 2,
    pairs: [done, failed],
  });
  const live = await liveFixture(context, initial);
  await page.goto('/projects/demo/analysis');
  const area = analysisRegion(page);
  await expandGroup(area.getByRole('group', { name: /^Возможные противоречия/ }));
  await expandGroup(area.getByRole('group', { name: /^Ошибки обработки/ }));
  await expect(area.getByText('Возможные противоречия: 1', { exact: true })).toBeVisible();
  await expect(area.getByText('Ошибки обработки: 1', { exact: true })).toBeVisible();
  live.set(
    complete({
      status: 'running',
      stage: 'comparing',
      outcome: '',
      totalPairs: 2,
      processedPairs: 1,
      pairs: [done, candidate('failed', 1, 'running')],
      activePairId: 'failed',
    }),
  );
  await area.getByRole('button', { name: 'Повторить неудавшиеся пары', exact: true }).click();
  await expect(area.getByText('Возможные противоречия: 1', { exact: true })).toBeVisible();
  await expect(area.getByText('На проверке: 1', { exact: true })).toBeVisible();
  await expect(area.getByRole('article', { name: 'Пара 1', exact: true })).toHaveCount(1);
  expect(live.stats().starts).toBe(0);
  expect(live.stats().retries).toBe(1);
  expect(live.stats().operations[0]).toEqual({
    name: 'retry',
    variables: { projectId: 'demo', analysisId: 'run-1' },
  });
  await expect.poll(() => live.stats().waiting).toBeGreaterThan(0);
  live.set(
    complete({
      stale: true,
      status: 'failed',
      errorCode: 'SOURCE_CHANGED',
      totalPairs: 2,
      processedPairs: 2,
      pairs: [done, failed],
    }),
  );
  live.send('changed', false, ['project:demo:requirements']);
  await expect(
    area.getByText(
      'Результат устарел: требования или профиль модели изменились. Повторите анализ.',
      { exact: true },
    ),
  ).toBeVisible();
  await expect(
    area.getByRole('button', { name: 'Повторить неудавшиеся пары', exact: true }),
  ).toHaveCount(0);
});

test('large groups use global coverage and append bounded cursor batches', async ({ page }) => {
  const pairs = Array.from({ length: 45 }, (_, index) =>
    candidate(`compatible-${index}`, index, 'completed', 'compatible'),
  );
  await fixture(
    page,
    complete({
      totalPairs: 4950,
      processedPairs: 45,
      reusedPairs: 30,
      newPairs: 15,
      completedPairs: 45,
      compatiblePairs: 45,
      pendingPairs: 4905,
      pairs,
    }),
  );
  const requests: Record<string, unknown>[] = [];
  page.on('request', (request) => {
    if (request.url().endsWith('/api/graphql')) {
      const payload = request.postDataJSON();
      if (payload.query.includes('analysisPairsConnection(')) requests.push(payload.variables);
    }
  });
  await page.goto('/projects/demo/analysis?listMode=pages&page=2');
  const area = analysisRegion(page);
  await expect(area.getByText('Обработано 45 из 4950', { exact: true })).toBeVisible();
  await expect(area.getByText('Противоречий не обнаружено: 45', { exact: true })).toBeVisible();
  await expect(area.getByText('На проверке: 4905', { exact: true })).toBeVisible();
  await expect(
    area.getByText(
      'Переиспользовано: 30; проверено заново: 15; ожидает: 4905; в работе: 0; ошибок: 0.',
      { exact: true },
    ),
  ).toBeVisible();
  const group = area.getByRole('group', { name: 'Противоречий не обнаружено: 45', exact: true });
  await expandGroup(group);
  await expect(group.getByRole('article', { name: 'Пара 1', exact: true })).toBeVisible();
  await expect(group.getByLabel('Режим списка')).toHaveCount(0);
  await expect
    .poll(async () => {
      await group.evaluate((el) =>
        window.scrollBy(0, el.getBoundingClientRect().bottom - window.innerHeight),
      );
      return requests
        .filter((variables) => variables.verdict === 'compatible')
        .map((variables) => variables.after);
    })
    .toEqual([null, 'cursor-40']);
  await expect(group.getByRole('button', { name: 'Загрузить ещё', exact: true })).toHaveCount(0);
  expect(requests.every((variables) => variables.first === 40)).toBe(true);
});

test('closed analysis groups load independently only when expanded', async ({ page }) => {
  const compatible = candidate('compatible-one', 0, 'completed', 'compatible');
  const duplicate = candidate('duplicate-one', 1, 'completed', 'duplicate');
  await fixture(
    page,
    complete({
      totalPairs: 2,
      completedPairs: 2,
      compatiblePairs: 1,
      duplicatePairs: 1,
      pairs: [compatible, duplicate],
    }),
  );
  await page.addInitScript(() => {
    for (const key of ['collision', 'duplicate', 'compatible', 'insufficient', 'pending', 'failed'])
      sessionStorage.setItem(`group:analysis:demo:${key}`, 'false');
  });
  const requests: Record<string, unknown>[] = [];
  const summaries: string[] = [];
  page.on('request', (request) => {
    if (request.url().endsWith('/api/graphql')) {
      const payload = request.postDataJSON();
      if (payload.query.includes('ProjectAnalysis')) summaries.push(payload.query);
      if (payload.query.includes('analysisPairsConnection(')) requests.push(payload.variables);
    }
  });
  await page.goto('/projects/demo/analysis');
  const area = analysisRegion(page);
  const duplicateGroup = area.getByRole('group', { name: 'Дубли требований: 1', exact: true });
  const compatibleGroup = area.getByRole('group', {
    name: 'Противоречий не обнаружено: 1',
    exact: true,
  });
  await expect(duplicateGroup).toBeVisible();
  await expect(compatibleGroup).toBeVisible();
  await expect.poll(() => requests.length).toBe(0);
  expect(summaries.some((query) => /\bpairs\s*\{/.test(query))).toBe(false);
  expect(summaries.some((query) => /\bfindings\s*\{/.test(query))).toBe(false);
  await duplicateGroup.locator('summary').click();
  await expect.poll(() => requests.length).toBe(1);
  expect(requests[0]?.verdict).toBe('duplicate');
  await compatibleGroup.locator('summary').click();
  await expect.poll(() => requests.length).toBe(2);
  expect(requests[1]?.verdict).toBe('compatible');
});

test('history preserves the original generator profile and reused comparison provenance', async ({
  page,
}) => {
  const old = complete({
    id: 'old',
    createdAt: '2026-10-01',
    generatorProfile: 'old-profile',
    generatorProvenance: '{"model":"old-model","digest":"immutable-old"}',
    stale: true,
    pairs: [
      {
        ...candidate('old-pair', 0, 'completed', 'collision'),
        generatorProfile: 'old-profile',
        reusedFrom: 'original-check',
        checkedAt: '2026-10-01',
      },
    ],
  });
  const current = complete({
    id: 'new',
    createdAt: '2026-10-02',
    generatorProfile: 'new-profile',
    generatorProvenance: '{"model":"new-model","digest":"immutable-new"}',
    outcome: 'no_collisions_found',
    pairs: [candidate('new-pair', 0, 'completed', 'compatible')],
  });
  await page.route('**/api/events', (route) =>
    route.fulfill({ status: 200, contentType: 'text/event-stream', body: ': heartbeat\n\n' }),
  );
  await page.route('**/api/graphql', async (route) => {
    const { query, variables } = route.request().postDataJSON();
    let data: unknown;
    const selected = variables.analysisId === 'old' ? old : current;
    if (query.includes('analysisHistory(')) data = { analysisHistory: [current, old] };
    else if (query.includes('analysisPairsConnection('))
      data = {
        scope: { projectId: 'demo' },
        analysisPairsConnection: pairConnection(selected, variables),
      };
    else if (query.includes('analysisPair('))
      data = { analysisPair: pairDetail(selected, variables.pairId) };
    else if (query.includes('analysisPairs('))
      data = { scope: { projectId: 'demo' }, analysisPairs: pairPage(selected, variables) };
    else if (
      query.includes('projectAnalysisSummary(') ||
      query.includes('analysisRunMetadata(') ||
      query.includes('projectAnalysis(')
    )
      data = { projectAnalysis: selected };
    else
      data = {
        analysisDefaultThreshold: 0.65,
        project: {
          id: 'demo',
          name: 'History',
          goal: 'G',
          description: '',
          createdAt: 'now',
          updatedAt: 'now',
        },
      };
    await route.fulfill({
      json: {
        data,
        extensions: { cacheTags: ['projects', 'project:demo', 'project:demo:requirements'] },
      },
    });
  });
  await page.goto('/projects/demo/technical/analysis-history');
  const area = historyRegion(page);
  await expect(
    area.getByText('В проверенных парах коллизий не найдено', { exact: true }),
  ).toBeVisible();
  await area.getByRole('combobox', { name: 'История запусков' }).selectOption('old');
  await expect(area.getByText('Возможная коллизия найдена', { exact: true })).toBeVisible();
  const collision = area.getByRole('group', { name: /^Возможные противоречия/ });
  await expandGroup(collision);
  const oldPair = await expandPair(collision);
  const technical = oldPair.getByRole('group', { name: 'Техническая информация' });
  await technical.locator(':scope > summary').click();
  await expect(
    oldPair.getByText('Использован результат проверки original-check', { exact: true }),
  ).toBeVisible();
  await area.getByText('Профиль генератора и происхождение проверки', { exact: true }).click();
  await expect(area.locator('pre')).toHaveText(old.generatorProvenance);
  await area.getByRole('combobox', { name: 'История запусков' }).selectOption('');
  await expect(
    area.getByText('В проверенных парах коллизий не найдено', { exact: true }),
  ).toBeVisible();
  await expect(
    area.getByText('Использован результат проверки original-check', { exact: true }),
  ).toHaveCount(0);
});

test('selection defaults to related with configurable threshold and all pairs is explicit', async ({
  page,
}) => {
  const calls = await fixture(page);
  const starts: Record<string, unknown>[] = [];
  page.on('request', (request) => {
    if (request.url().endsWith('/api/graphql')) {
      const payload = request.postDataJSON();
      if (payload.query.includes('startProjectAnalysis(')) starts.push(payload.variables);
    }
  });
  await page.goto('/projects/demo/analysis');
  const area = analysisRegion(page);
  await expect(area.getByRole('combobox', { name: 'Режим анализа' })).toHaveValue('related');
  await expect(area.getByRole('spinbutton', { name: 'Порог семантической близости' })).toHaveValue(
    '0.65',
  );
  expect(calls()).toBe(0);
  await area.getByRole('spinbutton', { name: 'Порог семантической близости' }).fill('0.78');
  await area.getByRole('button', { name: 'Проверить требования', exact: true }).click();
  await expect(area.getByText('Возможная коллизия найдена', { exact: true })).toBeVisible();
  expect(starts[0]).toEqual({ projectId: 'demo', mode: 'related', threshold: 0.78 });
  await area.getByRole('combobox', { name: 'Режим анализа' }).selectOption('all');
  await expect(area.getByRole('spinbutton', { name: 'Порог семантической близости' })).toHaveCount(
    0,
  );
  await area.getByRole('button', { name: 'Начать новый анализ', exact: true }).click();
  await expect.poll(() => starts.length).toBe(2);
  expect(starts[1]).toEqual({ projectId: 'demo', mode: 'all', threshold: 0.78 });
});

test('replacing a running analysis requires an explicit wait or cancel strategy', async ({
  page,
}) => {
  const current = complete({ id: 'running-1', status: 'running', stage: 'comparing' });
  let replacementVariables: Record<string, unknown> | undefined;
  const calls = await fixture(page, current, undefined, undefined, (variables) => {
    replacementVariables = variables;
    return complete({
      id: 'running-1',
      status: 'running',
      stage: 'waiting_current_pair',
      mode: 'all',
    });
  });
  const replacements: Record<string, unknown>[] = [];
  page.on('request', (request) => {
    if (request.url().endsWith('/api/graphql')) {
      const payload = request.postDataJSON();
      if (payload.query.includes('replaceProjectAnalysis(')) replacements.push(payload.variables);
    }
  });
  await page.goto('/projects/demo/analysis');
  const area = analysisRegion(page);
  await area.getByRole('combobox', { name: 'Режим анализа' }).selectOption('all');
  expect(calls()).toBe(0);
  await expect(
    area.getByRole('button', { name: 'Начать новый анализ', exact: true }),
  ).toBeDisabled();
  await area.getByRole('button', { name: 'Заменить параметры анализа' }).click();
  await expect.poll(() => replacements.length).toBe(1);
  await expect.poll(() => replacementVariables).toEqual(replacements[0]);
  await expect(
    area.getByRole('status').filter({ hasText: 'Дожидаемся завершения текущей пары' }),
  ).toBeVisible();
  expect(replacements[0]).toEqual({
    projectId: 'demo',
    analysisId: 'running-1',
    mode: 'all',
    threshold: 0.65,
    strategy: 'wait',
  });
});

test('replacing an analysis can explicitly cancel the active inference', async ({ page }) => {
  const current = complete({ id: 'running-cancel', status: 'running', stage: 'comparing' });
  let replacementVariables: Record<string, unknown> | undefined;
  await fixture(page, current, undefined, undefined, (variables) => {
    replacementVariables = variables;
    return complete({
      id: 'running-cancel',
      status: 'failed',
      errorCode: 'REPLACED',
      failedPairs: 1,
      pairs: [candidate('failed', 0, 'failed')],
    });
  });
  await page.goto('/projects/demo/analysis');
  const area = analysisRegion(page);
  await area.getByRole('combobox', { name: 'Режим анализа' }).selectOption('all');
  await area.getByRole('radio', { name: 'Сразу отменить текущий вызов модели' }).check();
  await area.getByRole('button', { name: 'Заменить параметры анализа' }).click();
  await expect.poll(() => replacementVariables?.strategy).toBe('cancel');
  await expect(area.getByText('Этот анализ заменён новым запуском.')).toBeVisible();
  await expect(area.getByText(/Проверьте доступность локальной модели/)).toHaveCount(0);
  await expect(area.getByRole('button', { name: 'Повторить ошибки' })).toHaveCount(0);
});

test('duplicate group distinguishes deterministic equality from model suggestions and shows unselected coverage', async ({
  page,
}) => {
  const exact = {
    ...candidate('exact', 0, 'completed', 'duplicate'),
    resultOrigin: 'exact_text_v1',
    isExactDuplicate: true,
    selectionReasons: ['exact_text'],
    similarityScore: null,
    explanation: 'analysis.exactDuplicateExplanation',
  };
  const semantic = {
    ...candidate('semantic', 1, 'completed', 'duplicate'),
    resultOrigin: 'model',
    explanation: 'Возможно, оба требования описывают одно обязательство.',
  };
  await fixture(
    page,
    complete({
      totalPairs: 2,
      possiblePairs: 4950,
      notSelectedPairs: 4948,
      processedPairs: 2,
      pairs: [exact, semantic],
    }),
  );
  await page.goto('/projects/demo/analysis');
  const area = analysisRegion(page),
    group = area.getByRole('group', { name: 'Дубли требований: 2', exact: true });
  await expandGroup(group);
  const exactCard = await expandPair(group, 0);
  const semanticCard = await expandPair(group, 1);
  await expect(group.getByRole('article')).toHaveCount(2);
  await expect(
    exactCard.getByText(
      'Тексты требований совпадают после нормализации пробелов и переносов. Отрицания, числа, пунктуация и регистр сохранены. Требования не изменены.',
      { exact: true },
    ),
  ).toBeVisible();
  await expect(
    exactCard.getByText('analysis.exactDuplicateExplanation', { exact: true }),
  ).toHaveCount(0);
  const exactTechnical = exactCard.getByRole('group', { name: 'Техническая информация' });
  await exactTechnical.locator(':scope > summary').click();
  await expect(
    exactTechnical.getByText('Источник: алгоритм exact_text_v1; без вызова модели', {
      exact: true,
    }),
  ).toBeVisible();
  const semanticTechnical = semanticCard.getByRole('group', { name: 'Техническая информация' });
  await semanticTechnical.locator(':scope > summary').click();
  await expect(
    semanticTechnical.getByText('Источник: модель; вывод требует проверки человеком', {
      exact: true,
    }),
  ).toBeVisible();
  await expect(
    semanticCard.getByText('Возможно, оба требования описывают одно обязательство.', {
      exact: true,
    }),
  ).toBeVisible();
  await expect(area.getByText('Всего возможных пар проекта: 4950', { exact: true })).toBeVisible();
  await expect(area.getByText('Отобрано в очередь: 2', { exact: true })).toBeVisible();
  await expect(
    area.getByText('Не отобрано и не проверено в этом запуске: 4948', { exact: true }),
  ).toBeVisible();
});

test('revoked access clears saved pair texts and history after invalidation', async ({
  page,
  context,
}) => {
  const live = await liveFixture(context, complete());
  await page.goto('/projects/demo/technical/analysis-history');
  const collision = historyRegion(page).getByRole('group', { name: /^Возможные противоречия/ });
  await expandGroup(collision);
  await expandPair(collision);
  await expect(historyRegion(page).getByText(sources[0].text, { exact: true })).toBeVisible();
  await expect.poll(() => live.stats().waiting).toBeGreaterThan(0);
  live.deny();
  live.send('access-revoked', false, ['project:demo:requirements']);
  await expect(page.getByText(sources[0].text, { exact: true })).toHaveCount(0);
  await expect(page.getByText(sources[1].text, { exact: true })).toHaveCount(0);
  await expect(page.getByRole('combobox', { name: 'История запусков' })).toHaveCount(0);
});

test('scrolling through analysis history appends runs and stops at the final batch', async ({
  page,
}) => {
  await fixture(page, complete());
  const runs = Array.from({ length: 42 }, (_, index) => ({
    ...complete(),
    id: `history-${index}`,
  }));
  const offsets: number[] = [];
  await page.route('**/api/graphql', async (route) => {
    const { query, variables } = route.request().postDataJSON();
    if (!query.includes('analysisHistory(')) return route.fallback();
    offsets.push(variables.offset);
    const history = runs.slice(variables.offset, variables.offset + variables.limit);
    await route.fulfill({ json: { data: { analysisHistory: history } } });
  });
  await page.goto('/projects/demo/technical/analysis-history');
  const history = historyRegion(page).getByLabel('История запусков');
  await expect(history.locator('option')).toHaveCount(21);
  await expect(history).toBeVisible();
  await history.evaluate((el) => el.scrollTo(0, el.scrollHeight));
  await expect(history.locator('option')).toHaveCount(41);
  await expect(history.locator('option[value="history-0"]')).toHaveCount(1);
  await history.evaluate((el) => el.scrollTo(0, el.scrollHeight));
  await expect(history.locator('option')).toHaveCount(43);
  expect(offsets).toEqual([0, 20, 40]);
  await expect(
    historyRegion(page).getByRole('button', { name: 'Загрузить ещё', exact: true }),
  ).toHaveCount(0);
  await expect(history.locator('option[value="history-41"]')).toHaveCount(1);
});

test('historical failures cannot retry work after a newer run exists', async ({ page }) => {
  const current = complete({
    id: 'latest',
    status: 'failed',
    errorCode: 'TIMEOUT',
    pairs: [{ ...candidate('failed', 0, 'failed'), errorCode: 'TIMEOUT' }],
  });
  const old = { ...current, id: 'old', createdAt: '2025-12-31T23:59:59.999Z' };
  await fixture(page, current);
  await page.route('**/api/graphql', async (route) => {
    const { query, variables } = route.request().postDataJSON();
    if (query.includes('analysisHistory(')) {
      await route.fulfill({ json: { data: { analysisHistory: [current, old] } } });
    } else if (
      (query.includes('projectAnalysis(') || query.includes('analysisRunMetadata(')) &&
      !query.includes('analysisPairs(')
    ) {
      await route.fulfill({
        json: { data: { projectAnalysis: variables.analysisId === 'old' ? old : current } },
      });
    } else await route.fallback();
  });
  await page.goto('/projects/demo/analysis');
  await expect(
    analysisRegion(page).getByRole('button', { name: 'Повторить неудавшиеся пары', exact: true }),
  ).toBeVisible();
  await page.goto('/projects/demo/technical/analysis-history');
  const area = historyRegion(page);
  const retry = area.getByRole('button', { name: 'Повторить неудавшиеся пары', exact: true });
  await expect(retry).toHaveCount(0);
  await area.getByRole('combobox', { name: 'История запусков' }).selectOption('old');
  await expect(area.getByText('Ошибки обработки: 1', { exact: true })).toBeVisible();
  await expect(retry).toHaveCount(0);
  await area.getByRole('combobox', { name: 'История запусков' }).selectOption('');
  await expect(retry).toHaveCount(0);
});

test('cancel stops the whole run, preserves results and persists across reload', async ({
  page,
}) => {
  let release!: () => void;
  const pending = new Promise<void>((resolve) => {
    release = resolve;
  });
  const saved = candidate('saved', 0, 'completed', 'collision');
  const running = complete({
    status: 'running',
    outcome: '',
    totalPairs: 3,
    pairs: [saved, candidate('active', 1, 'running'), candidate('queued', 2, 'pending')],
  });
  const cancelled = complete({
    status: 'failed',
    errorCode: 'CANCELLED',
    outcome: '',
    totalPairs: 3,
    processedPairs: 1,
    pairs: [
      saved,
      ...['active', 'queued'].map((id, i) => ({
        ...candidate(id, i + 1, 'failed'),
        errorCode: 'CANCELLED',
      })),
    ],
  });
  const starts = await fixture(page, running, undefined, async () => {
    await pending;
    return cancelled;
  });
  await page.goto('/projects/demo/analysis');
  const cancel = page.getByRole('button', { name: 'Отменить анализ всех пар', exact: true });
  await cancel.click();
  await expect(cancel).toBeDisabled();
  release();
  await expect(page.getByText('Анализ отменён', { exact: true })).toBeVisible();
  await expect(cancel).toHaveCount(0);
  await expect(
    page.getByRole('button', { name: 'Начать новый анализ', exact: true }),
  ).toBeEnabled();
  await expect(
    page.getByRole('group', { name: 'Возможные противоречия: 1', exact: true }),
  ).toBeVisible();
  await page.reload();
  await expect(page.getByText('Анализ отменён', { exact: true })).toBeVisible();
  expect(starts()).toBe(0);
});

test('cancel failure leaves the running analysis available for another attempt', async ({
  page,
}) => {
  await fixture(page, complete({ status: 'running', outcome: '' }));
  await page.route('**/api/graphql', async (route) => {
    if (!route.request().postDataJSON().query.includes('cancelProjectAnalysis(')) {
      await route.fallback();
      return;
    }
    await route.fulfill({ json: { errors: [{ message: 'unavailable' }] } });
  });
  await page.goto('/projects/demo/analysis');
  const cancel = page.getByRole('button', { name: 'Отменить анализ всех пар', exact: true });
  await cancel.click();
  await expect(cancel).toBeEnabled();
  await expect(page.getByText('Анализ выполняется', { exact: true })).toBeVisible();
  await expect(page.getByText('Анализ отменён', { exact: true })).toHaveCount(0);
});

for (const { width, zoom } of layoutCases) {
  test(`responsive analysis at ${width}px zoom ${zoom} keeps long sources and provenance inside groups`, async ({
    page,
  }) => {
    await setLayout(page, width, zoom);
    const text = `${'https://example.test/Длинный_идентификатор'.repeat(20)}\nSecond line / вторая строка`;
    const provenance = JSON.stringify({
      model: 'local-model',
      digest: 'abcdef0123456789'.repeat(40),
    });
    await fixture(
      page,
      complete({
        generatorProvenance: provenance,
        generatorProfile: text,
        selectionProfile: text,
        embeddingProfile: text,
        pairs: [
          {
            ...candidate('long-pair', 0, 'completed', 'collision'),
            left: { ...sources[0], text },
            right: { ...sources[1], text },
            explanation: text,
          },
        ],
      }),
    );
    await page.goto('/projects/demo/analysis');
    for (const locale of ['ru', 'en'] as const) {
      await openProjectMenu(page);
      await page.locator('.language select').selectOption(locale);
      const provenanceGroup = page.getByText(
        locale === 'ru'
          ? 'Профиль генератора и происхождение проверки'
          : 'Generator profile and comparison provenance',
        { exact: true },
      );
      if (
        (await provenanceGroup.locator('xpath=ancestor::details[1]').getAttribute('open')) === null
      )
        await provenanceGroup.click();
      await expect(page.locator('pre')).toHaveText(provenance);
      const collision = page.getByRole('group', {
        name: locale === 'ru' ? 'Возможные противоречия: 1' : 'Possible contradictions: 1',
        exact: true,
      });
      await expandGroup(collision);
      const pair = await expandPair(collision);
      await expect(pair.locator('.analysis-source').first()).toContainText(text);
      await expectLayout(page);
    }
  });
}

test('selected history can be marked and deleted only after confirmation', async ({ page }) => {
  const latest = complete({ id: 'active', status: 'running' });
  const old = complete({ id: 'older', createdAt: '2026-01-01T00:00:00Z', stale: true });
  const deadline = '2026-12-03T12:00:00Z';
  let scheduled = false;
  let deleted = false;
  await fixture(page, latest);
  await page.route('**/api/graphql', async (route) => {
    const { operationName, variables } = route.request().postDataJSON();
    const saved = {
      ...old,
      revision: scheduled ? '99' : old.revision,
      deletionScheduledFor: scheduled ? deadline : null,
    };
    if (operationName === 'AnalysisHistory') {
      return route.fulfill({
        json: { data: { analysisHistory: deleted ? [latest] : [latest, saved] } },
      });
    }
    if (operationName === 'ProjectAnalysisSummary') {
      return route.fulfill({
        json: {
          data: {
            analysisDeletionRetentionDays: 12,
            projectAnalysis: variables.analysisId === old.id ? (deleted ? null : saved) : latest,
          },
        },
      });
    }
    if (operationName === 'ScheduleAnalysisDeletion' || operationName === 'DeleteMarkedAnalysis') {
      expect(variables).toEqual({ projectId: 'demo', analysisId: old.id });
      if (operationName === 'ScheduleAnalysisDeletion') {
        scheduled = true;
        return route.fulfill({ json: { data: { scheduleAnalysisDeletion: true } } });
      }
      expect(scheduled).toBe(true);
      deleted = true;
      return route.fulfill({ json: { data: { deleteMarkedAnalysis: true } } });
    }
    return route.fallback();
  });
  const names: string[] = [];
  page.on('request', (request) => {
    if (request.url().endsWith('/api/graphql')) names.push(request.postDataJSON().operationName);
  });
  await page.goto('/projects/demo/analysis');
  await expect(analysisRegion(page).getByText('Анализ выполняется', { exact: true })).toBeVisible();
  await expect(analysisRegion(page).getByLabel('История запусков')).toHaveCount(0);
  expect(names).not.toContain('AnalysisHistory');
  await page.getByRole('link', { name: 'Технический раздел', exact: true }).click();
  await page.getByRole('main').getByRole('link', { name: 'История запусков', exact: true }).click();
  await expect(page).toHaveTitle('История запусков — Project Creator');
  const area = historyRegion(page);
  const mark = area.getByRole('button', { name: 'Удалить через 12 дней' });
  const purge = area.getByRole('button', { name: 'Удалить безвозвратно', exact: true });
  await expect(mark).toHaveCount(0);
  const history = area.getByLabel('История запусков');
  await history.selectOption(old.id);
  await expect(area.getByText('Возможная коллизия найдена', { exact: true })).toBeVisible();
  await expect(mark).toBeVisible();
  await expect(purge).toHaveCount(0);
  await mark.click();
  await expect(area.locator('time')).toHaveAttribute('datetime', deadline);
  await expect(history.locator('option:checked')).toContainText('Удаление');
  await purge.click();
  const dialog = page.getByRole('dialog', { name: 'Удалить запуск безвозвратно?' });
  await expect(dialog.getByText(old.id, { exact: false })).toBeVisible();
  await expect(dialog.getByRole('button', { name: 'Отмена' })).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  expect(deleted).toBe(false);
  await purge.click();
  await dialog.getByRole('button', { name: 'Удалить безвозвратно' }).click();
  await expect(history).toHaveValue('');
  await expect(history.locator('option[value="older"]')).toHaveCount(0);
  await expect(area.getByText('Анализ выполняется', { exact: true })).toBeVisible();
  expect(deleted).toBe(true);
});

test('history invalidation replaces a deleted latest run and clears a deleted selection', async ({
  page,
  context,
}) => {
  const old = complete({
    id: 'old',
    createdAt: '2025-01-01T00:00:00Z',
    outcome: 'no_collisions_found',
  });
  const latest = complete({ id: 'new' });
  const live = await liveFixture(context, latest);
  let runs = [latest, old];
  await page.route('**/api/graphql', (route) => {
    const { operationName, variables } = route.request().postDataJSON();
    if (operationName === 'AnalysisHistory')
      return route.fulfill({ json: { data: { analysisHistory: runs } } });
    if (operationName === 'ProjectAnalysisSummary')
      return route.fulfill({
        json: {
          data: {
            analysisDeletionRetentionDays: 12,
            projectAnalysis:
              (variables.analysisId
                ? runs.find((item) => item.id === variables.analysisId)
                : runs[0]) ?? null,
          },
        },
      });
    return route.fallback();
  });
  await page.goto('/projects/demo/technical/analysis-history');
  const area = historyRegion(page);
  const history = area.getByLabel('История запусков');
  await expect(area.getByText('Возможная коллизия найдена', { exact: true })).toBeVisible();
  await expect.poll(() => live.stats().waiting).toBeGreaterThan(0);
  runs = [old];
  live.send('remove-latest', false, ['project:demo:analysis-history']);
  await expect(
    area.getByText('В проверенных парах коллизий не найдено', { exact: true }),
  ).toBeVisible();
  await history.selectOption(old.id);
  await expect(history).toHaveValue(old.id);
  await expect.poll(() => live.stats().waiting).toBeGreaterThan(0);
  runs = [];
  live.send('remove-last', false, ['project:demo:analysis-history']);
  await expect(history).toHaveCount(0);
  await expect(area.getByText('Сохранённых запусков пока нет.', { exact: true })).toBeVisible();
  await expect(
    area.getByText('В проверенных парах коллизий не найдено', { exact: true }),
  ).toHaveCount(0);
});

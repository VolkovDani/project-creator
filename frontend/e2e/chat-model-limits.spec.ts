import { expect, type Page } from '@playwright/test';
import type { ChatModelLimitFieldsFragment } from '../lib/generated';
import { mockBackend, test } from './backend';

const overview = '/projects/demo/technical';
const url = `${overview}/token-limits`;

async function mockSettings(
  page: Page,
  {
    canEdit: initialCanEdit = true,
    entry = url,
    localModel = {},
  }: {
    canEdit?: boolean;
    entry?: string;
    localModel?: Partial<ChatModelLimitFieldsFragment>;
  } = {},
) {
  const models: ChatModelLimitFieldsFragment[] = [
    {
      id: 'local',
      name: 'Local chat',
      roles: ['analysis'],
      counting: 'exact',
      contextTokens: 4097,
      maxPromptTokens: 4096,
      maxResponseTokens: 1024,
      promptTokens: null,
      responseTokens: 256,
      supportsThinkingBudget: true,
      maxThinkingTokenBudget: 512,
      defaultThinkingTokenBudget: 128,
      thinkingTokenBudget: null,
      ...localModel,
    },
    {
      id: 'remote',
      name: 'Compatible chat',
      roles: ['summaries'],
      counting: 'estimated',
      contextTokens: null,
      maxPromptTokens: null,
      maxResponseTokens: null,
      promptTokens: null,
      responseTokens: null,
      supportsThinkingBudget: false,
      maxThinkingTokenBudget: null,
      defaultThinkingTokenBudget: null,
      thinkingTokenBudget: null,
    },
  ];
  const writes: unknown[] = [];
  let canEdit = initialCanEdit;
  let reads = 0;
  let rejectNextSave = false;
  type EventWindow = Window & { pushLimitsEvent: (frame: string) => void };
  await page.addInitScript(() => {
    const fetch = window.fetch;
    window.fetch = (input, init) => {
      if (String(input) !== '/api/events') return fetch(input, init);
      const body = new ReadableStream<Uint8Array>({
        start(controller) {
          (window as unknown as EventWindow).pushLimitsEvent = (frame) =>
            controller.enqueue(new TextEncoder().encode(frame));
        },
      });
      return Promise.resolve(
        new Response(body, { headers: { 'content-type': 'text/event-stream' } }),
      );
    };
  });
  mockBackend((route) => {
    const { operationName, variables } = route.payload;
    switch (operationName) {
      case 'ProjectDetail':
        return route.fulfill({
          json: { data: { project: { id: 'demo', name: 'Проект', description: '', goal: '' } } },
        });
      case 'ChatModelLimits':
        expect(variables).toEqual({ projectId: 'demo' });
        reads++;
        return route.fulfill({
          json: { data: { chatModelLimits: { canEdit, models: canEdit ? models : [] } } },
        });
      case 'SetChatModelLimit': {
        expect(variables.projectId).toBe('demo');
        expect(variables.modelId).toBe('local');
        writes.push(variables.input);
        if (rejectNextSave) {
          rejectNextSave = false;
          return route.fulfill({
            json: {
              data: {
                setChatModelLimit: {
                  model: null,
                  fieldErrors: [
                    {
                      path: ['input', 'responseTokens'],
                      code: 'INVALID_RANGE',
                      messageKey: 'chatLimits.invalidTokens',
                      params: [
                        { key: 'min', value: 1 },
                        { key: 'max', value: 512 },
                      ],
                    },
                  ],
                },
              },
            },
          });
        }
        const model = Object.assign(models[0], variables.input);
        return route.fulfill({
          json: { data: { setChatModelLimit: { model, fieldErrors: [] } } },
        });
      }
      default:
        return route.fulfill({ json: { data: {} } });
    }
  });
  await page.goto(entry);
  return {
    writes,
    reads: () => reads,
    rejectNextSave: () => {
      rejectNextSave = true;
    },
    updateLocal: (values: Partial<ChatModelLimitFieldsFragment>) =>
      Object.assign(models[0], values),
    revoke: () => {
      canEdit = false;
    },
    push: (frame: string) =>
      page.evaluate((event) => (window as unknown as EventWindow).pushLimitsEvent(event), frame),
  };
}

test('opens token limits from the technical overview', async ({ page }) => {
  const settings = await mockSettings(page, { entry: overview });
  const title = 'Лимиты токенов моделей';
  const link = page.getByRole('main').getByRole('link', { name: title });
  await expect(link).toHaveAttribute('href', url);
  await expect(page.getByRole('spinbutton')).toHaveCount(0);
  expect(settings.reads()).toBe(0);
  await link.click();
  await expect(page).toHaveURL(url);
  await expect(page.getByRole('heading', { name: title, level: 2 })).toBeVisible();
  await expect(page.getByRole('group', { name: 'Local chat' })).toBeVisible();
});

test('describes the available range before editing and rejects a value above the model ceiling', async ({
  page,
}) => {
  const { writes } = await mockSettings(page);
  const local = page.getByRole('group', { name: 'Local chat' });
  const prompt = local.getByRole('spinbutton').first();
  const response = local.getByRole('spinbutton').last();
  await expect(prompt).toHaveAccessibleDescription(/1.*4\s?096/);
  await expect(response).toHaveAccessibleDescription(/1.*1\s?024/);
  await expect(response).toHaveAttribute('max', '1024');
  await expect(prompt).toHaveAccessibleDescription(/256.*3\s?841/);
  await response.fill('');
  await expect(prompt).toHaveAccessibleDescription(/1\s?024.*3\s?073/);
  await response.fill('1');
  await expect(prompt).toHaveAccessibleDescription(/резерве 1 .*4\s?096/);
  await response.fill('1025');
  await local.getByRole('button', { name: 'Сохранить' }).click();
  await expect(local.getByRole('alert')).toContainText('1024');
  expect(writes).toEqual([]);
  const remote = page.getByRole('group', { name: 'Compatible chat' });
  await expect(remote.getByRole('spinbutton').first()).toHaveAccessibleDescription(
    /Предел модели неизвестен/,
  );
});

test('validates, saves, reloads and restores the limits for an individual chat model', async ({
  page,
}) => {
  const { writes } = await mockSettings(page);
  const settings = page.getByRole('region', { name: 'Лимиты токенов моделей' });
  const local = settings.getByRole('group', { name: 'Local chat' });
  const remote = settings.getByRole('group', { name: 'Compatible chat' });
  await expect(settings.getByText(/для всей установки/)).toBeVisible();
  await expect(local.getByText(/Подсчёт токенизатором/)).toBeVisible();
  await expect(remote.getByText(/Оценочный подсчёт токенов/)).toBeVisible();
  const prompt = local.getByRole('spinbutton', { name: 'Максимум токенов запроса' });
  const response = local.getByRole('spinbutton', { name: 'Максимум токенов ответа' });
  const save = local.getByRole('button', { name: 'Сохранить' });
  await expect(response).toHaveValue('256');
  await prompt.fill('0');
  await save.click();
  await expect(prompt).toHaveAttribute('aria-invalid', 'true');
  await expect(local.getByRole('alert')).toContainText('Целое число');
  expect(writes).toEqual([]);
  await prompt.fill('100');
  await save.click();
  await expect(local.getByRole('status')).toHaveText('Лимиты сохранены.');
  expect(writes).toEqual([{ promptTokens: 100, responseTokens: 256 }]);
  await page.reload();
  await expect(prompt).toHaveValue('100');
  await local.getByRole('button', { name: 'Восстановить значения по умолчанию' }).click();
  await expect(prompt).toHaveValue('');
  await expect(response).toHaveValue('');
  expect(writes).toEqual([
    { promptTokens: 100, responseTokens: 256 },
    { promptTokens: null, responseTokens: null, thinkingTokenBudget: null },
  ]);
});

test('hides installation model settings if the operator cannot edit', async ({ page }) => {
  const { writes } = await mockSettings(page, { canEdit: false });
  const settings = page.getByRole('region', { name: 'Лимиты токенов моделей' });
  await expect(settings.getByText(/только владелец установки/)).toBeVisible();
  await expect(settings.getByText('Local chat')).toHaveCount(0);
  await expect(settings.getByRole('button', { name: 'Сохранить' })).toHaveCount(0);
  expect(writes).toEqual([]);
});

test('preserves a draft on server validation failure and applies live access changes', async ({
  page,
}) => {
  const settings = await mockSettings(page);
  const local = page.getByRole('group', { name: 'Local chat' });
  const prompt = local.getByRole('spinbutton', { name: 'Максимум токенов запроса' });
  const response = local.getByRole('spinbutton', { name: 'Максимум токенов ответа' });
  await expect(response).toHaveValue('256');
  settings.rejectNextSave();
  await prompt.fill('1024');
  await response.fill('513');
  await local.getByRole('button', { name: 'Сохранить' }).click();
  await expect(prompt).not.toHaveAttribute('aria-invalid', 'true');
  await expect(response).toHaveAttribute('aria-invalid', 'true');
  await expect(local.getByRole('alert')).toHaveText('Целое число от 1 до 512.');
  await expect(response).toHaveValue('513');
  await page.reload();
  await expect(response).toHaveValue('256');
  await prompt.fill('2048');
  settings.updateLocal({ responseTokens: 400 });
  const event =
    'id: 1\nevent: cache.invalidate\ndata: {"schemaVersion":1,"keys":["chat-model-limits"]}\n\n';
  await settings.push(event);
  await expect(response).toHaveValue('400');
  await expect(prompt).toHaveValue('2048');
  await settings.push(event);
  const reads = settings.reads();
  settings.revoke();
  await settings.push('id: 2\nevent: cache.reset\ndata: {"schemaVersion":1}\n\n');
  await expect(page.getByText(/только владелец установки/)).toBeVisible();
  await expect(local).toHaveCount(0);
  expect(settings.reads()).toBe(reads + 1);
});

test('saves inherited, disabled and numeric thinking budgets independently', async ({ page }) => {
  const { writes } = await mockSettings(page);
  const local = page.getByRole('group', { name: 'Local chat' });
  const remote = page.getByRole('group', { name: 'Compatible chat' });
  const mode = local.getByRole('combobox', { name: 'Бюджет рассуждений' });
  const budget = local.getByRole('spinbutton', { name: 'Токены на рассуждения' });
  const save = local.getByRole('button', { name: 'Сохранить' });
  await expect(mode).toHaveValue('inherit');
  await expect(mode).toHaveAccessibleDescription(/128.*512/);
  await expect(
    remote.getByText('Профиль не поддерживает настройку бюджета рассуждений.'),
  ).toBeVisible();
  await expect(remote.getByRole('combobox')).toHaveCount(0);

  await mode.selectOption({ label: 'Задать число токенов' });
  await budget.fill('513');
  await save.click();
  await expect(budget).toHaveAttribute('aria-invalid', 'true');
  await expect(local.getByRole('alert')).toContainText('255');
  expect(writes).toEqual([]);

  await budget.fill('192');
  await save.click();
  await expect(local.getByRole('status')).toHaveText('Лимиты сохранены.');
  expect(writes.at(-1)).toMatchObject({ thinkingTokenBudget: 192 });
  await page.reload();
  await expect(budget).toHaveValue('192');
  await mode.selectOption({ label: 'Отключить рассуждения' });
  await save.click();
  await expect(local.getByRole('status')).toHaveText('Лимиты сохранены.');
  expect(writes.at(-1)).toMatchObject({ thinkingTokenBudget: 0 });
  await page.reload();
  await expect(mode).toHaveValue('off');
  await mode.selectOption({ label: 'Использовать настройку профиля' });
  await save.click();
  await expect(local.getByRole('status')).toHaveText('Лимиты сохранены.');
  expect(writes.at(-1)).toMatchObject({ thinkingTokenBudget: null });
});

test('allows inherit and off when the profile publishes no numeric ceiling', async ({ page }) => {
  await mockSettings(page, {
    localModel: { maxThinkingTokenBudget: null, defaultThinkingTokenBudget: null },
  });
  const local = page.getByRole('group', { name: 'Local chat' });
  const mode = local.getByRole('combobox', { name: 'Бюджет рассуждений' });
  await expect(mode.getByRole('option')).toHaveCount(2);
  await expect(mode.getByRole('option', { name: 'Отключить рассуждения' })).toHaveCount(1);
  await expect(mode.getByRole('option', { name: 'Использовать настройку профиля' })).toHaveCount(1);
});

test('clears a saved thinking override when the profile stops supporting the setting', async ({
  page,
}) => {
  const { writes } = await mockSettings(page, {
    localModel: {
      supportsThinkingBudget: false,
      maxThinkingTokenBudget: null,
      defaultThinkingTokenBudget: null,
      thinkingTokenBudget: 96,
    },
  });
  const local = page.getByRole('group', { name: 'Local chat' });
  const mode = local.getByRole('combobox', { name: 'Бюджет рассуждений' });
  await expect(mode.locator('option:checked')).toContainText('96');
  await mode.selectOption({ label: 'Использовать настройку профиля' });
  await local.getByRole('button', { name: 'Сохранить' }).click();
  await expect(local.getByRole('status')).toHaveText('Лимиты сохранены.');
  expect(writes.at(-1)).toMatchObject({ thinkingTokenBudget: null });
  await expect(mode).toHaveCount(0);
});

test('keeps an unsaved budget visible if the profile loses numeric support during editing', async ({
  page,
}) => {
  const settings = await mockSettings(page);
  const local = page.getByRole('group', { name: 'Local chat' });
  const mode = local.getByRole('combobox', { name: 'Бюджет рассуждений' });
  await mode.selectOption({ label: 'Задать число токенов' });
  await local.getByRole('spinbutton', { name: 'Токены на рассуждения' }).fill('128');
  settings.updateLocal({ maxThinkingTokenBudget: null });
  await settings.push(
    'id: 1\nevent: cache.invalidate\ndata: {"schemaVersion":1,"keys":["chat-model-limits"]}\n\n',
  );
  await expect(mode.locator('option:checked')).toContainText('128');
  await local.getByRole('button', { name: 'Сохранить' }).click();
  await expect(local.getByRole('alert')).toBeVisible();
  expect(settings.writes).toEqual([]);
  await mode.selectOption({ label: 'Отключить рассуждения' });
  await local.getByRole('button', { name: 'Сохранить' }).click();
  await expect(local.getByRole('status')).toHaveText('Лимиты сохранены.');
  expect(settings.writes.at(-1)).toMatchObject({ thinkingTokenBudget: 0 });
});

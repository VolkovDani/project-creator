import { expect, type Page, test } from '@playwright/test';
import type { ChatModelLimitFieldsFragment } from '../lib/generated';

const overview = '/projects/demo/technical';
const url = `${overview}/token-limits`;

async function mockSettings(page: Page, initialCanEdit = true, entry = url) {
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
  await page.route('**/api/graphql', (route) => {
    const { operationName, variables } = route.request().postDataJSON();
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
    setResponseCap: (value: number) => {
      models[0].responseTokens = value;
    },
    revoke: () => {
      canEdit = false;
    },
    push: (frame: string) =>
      page.evaluate((event) => (window as unknown as EventWindow).pushLimitsEvent(event), frame),
  };
}

test('opens token limits from the technical overview', async ({ page }) => {
  const settings = await mockSettings(page, true, overview);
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
    { promptTokens: null, responseTokens: null },
  ]);
});

test('hides installation model settings if the operator cannot edit', async ({ page }) => {
  const { writes } = await mockSettings(page, false);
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
  settings.setResponseCap(400);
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

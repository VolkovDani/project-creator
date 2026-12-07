import assert from 'node:assert/strict';
import { test } from 'node:test';
import en from '../../contracts/i18n/en.json' with { type: 'json' };
import ru from '../../contracts/i18n/ru.json' with { type: 'json' };
import { generationErrorMessage, summaryErrorMessage } from '../lib/i18n.ts';

const cases = {
  GENERATION_FAILED: [/cause.*unknown/i, /причина.*неизвестна/i],
  PROVIDER_UNAVAILABLE: [/could not reach the model service/i, /не удалось связаться/i],
  PROVIDER_INVALID_RESPONSE: [
    /invalid response from the model service/i,
    /некорректный ответ службы модели/i,
  ],
  MODEL_UNAVAILABLE: [/configured model is unavailable/i, /настроенная модель недоступна/i],
  INPUT_TOO_LONG: [/input.*exceeds/i, /входные данные.*превышают/i],
  TOKEN_BUDGET_UNAVAILABLE: [
    /could not determine.*token budget/i,
    /не удалось определить.*токенов/i,
  ],
  OUTPUT_TOKEN_LIMIT: [/response token limit/i, /лимит токенов ответа/i],
  TIMEOUT: [/timed out/i, /истекло время ожидания/i],
  INVALID_OUTPUT: [/invalid result/i, /некорректный результат/i],
  PROFILE_CHANGED: [/model profile changed/i, /профиль модели изменился/i],
  NPU_UNAVAILABLE: [/NPU is unavailable/i, /NPU недоступен/i],
  NPU_RECOVERY_FAILED: [/could not recover/i, /не удалось восстановить/i],
  NPU_WORKER_EXIT: [/worker exited/i, /рабочий процесс NPU.*завершился/i],
  PROVIDER_HTTP_400: [/HTTP 400.*request settings/i, /HTTP 400.*настройки запроса/i],
  PROVIDER_HTTP_401: [/HTTP 401.*credentials/i, /HTTP 401.*данные для входа/i],
  PROVIDER_HTTP_403: [/HTTP 403.*permissions/i, /HTTP 403.*права доступа/i],
  PROVIDER_HTTP_404: [/HTTP 404.*address.*model name/i, /HTTP 404.*адрес.*название модели/i],
  PROVIDER_HTTP_413: [/HTTP 413.*shorter input/i, /HTTP 413.*сократите/i],
  PROVIDER_HTTP_429: [/HTTP 429.*try again later/i, /HTTP 429.*повторите позже/i],
  PROVIDER_HTTP_502: [/HTTP 502.*check.*logs/i, /HTTP 502.*проверьте журналы/i],
  PROVIDER_HTTP_503: [/HTTP 503.*try again later/i, /HTTP 503.*повторите позже/i],
  PROVIDER_HTTP_418: [/HTTP 418.*check.*logs/i, /HTTP 418.*проверьте журналы/i],
};

test('model generation errors have localized explanations and actions', () => {
  for (const [code, [english, russian]] of Object.entries(cases)) {
    assert.match(generationErrorMessage('en', code) ?? '', english, code);
    assert.match(generationErrorMessage('ru', code) ?? '', russian, code);
  }
});

test('only established codes and HTTP error statuses receive model diagnostics', () => {
  for (const code of [
    'SOURCE_CHANGED',
    'PROVIDER_HTTP_200',
    'PROVIDER_HTTP_600',
    'PROVIDER_HTTP_401\n',
    'constructor',
  ]) {
    assert.equal(generationErrorMessage('en', code), undefined, code);
  }
  assert.match(generationErrorMessage('en', 'PROVIDER_HTTP_300') ?? '', /HTTP 300/);
  assert.match(generationErrorMessage('en', 'PROVIDER_HTTP_599') ?? '', /HTTP 599/);
});

test('model generation translations share keys and interpolation parameters', () => {
  const parameters = (dictionary: Record<string, string>) =>
    Object.fromEntries(
      Object.entries(dictionary)
        .filter(([key]) => key.startsWith('generation.'))
        .map(([key, text]) => [
          key,
          [...text.matchAll(/\{(\w+)\}/g)].map((match) => match[1]).sort(),
        ]),
    );
  assert.deepEqual(parameters(en), parameters(ru));
});

test('requirement summaries use model diagnostics and preserve summary validation explanations', () => {
  assert.match(summaryErrorMessage('en', 'INVALID_OUTPUT'), /invalid summary/i);
  assert.match(summaryErrorMessage('ru', 'INVALID_LANGUAGE'), /языку/i);
  assert.match(summaryErrorMessage('en', 'PROVIDER_HTTP_401'), /HTTP 401.*credentials/i);
  assert.match(summaryErrorMessage('ru', 'GENERATION_FAILED'), /журналы службы модели/i);
});

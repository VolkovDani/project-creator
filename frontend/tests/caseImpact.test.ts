import assert from 'node:assert/strict';
import test from 'node:test';
import en from '../../contracts/i18n/en.json' with { type: 'json' };
import ru from '../../contracts/i18n/ru.json' with { type: 'json' };

test('test case impact messages use the same keys and parameters in both locales', () => {
  const keys = (dictionary: Record<string, string>) =>
    Object.keys(dictionary)
      .filter((key) => key.startsWith('caseImpact.'))
      .sort();
  const params = (message: string) => message.match(/\{\w+\}/g)?.sort() ?? [];
  const english: Record<string, string> = en;
  const russian: Record<string, string> = ru;
  assert.deepEqual(keys(english), keys(russian));
  for (const key of keys(english))
    assert.deepEqual(params(english[key]), params(russian[key]), key);
});

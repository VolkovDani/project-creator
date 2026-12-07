import en from '../../contracts/i18n/en.json';
import ru from '../../contracts/i18n/ru.json';
export type Locale = 'ru' | 'en';
const dictionaries = { ru, en };
export function t(
  locale: Locale,
  key: string,
  params: Record<string, number | string> = {},
): string {
  const dict: Record<string, string> = dictionaries[locale];
  const template = dict[key] || dict['app.validationUnknown'];
  return template.replace(/\{(\w+)\}/g, (_, k: string) => String(params[k] ?? ''));
}

export function fieldErrorMessage(
  locale: Locale,
  error: { messageKey: string; params: { key: string; value: number }[] },
) {
  return t(locale, error.messageKey, Object.fromEntries(error.params.map((p) => [p.key, p.value])));
}

export function generationErrorMessage(locale: Locale, code: string) {
  const key = `generation.error.${code}`;
  if (Object.hasOwn(dictionaries[locale], key)) return t(locale, key);

  const httpStatus = /^PROVIDER_HTTP_([345][0-9]{2})$/u.exec(code);
  if (httpStatus?.[0] !== code) return undefined;
  const status = httpStatus[1];
  const httpKey = `generation.http.${status}`;
  return t(locale, Object.hasOwn(dictionaries[locale], httpKey) ? httpKey : 'generation.http', {
    status,
  });
}

export function summaryErrorMessage(locale: Locale, code: string) {
  const key = `summary.error.${code}`;
  return Object.hasOwn(dictionaries[locale], key)
    ? t(locale, key)
    : (generationErrorMessage(locale, code) ?? t(locale, 'summary.error', { code }));
}

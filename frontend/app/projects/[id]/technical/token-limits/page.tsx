'use client';
import { type FormEvent, useCallback, useId, useState } from 'react';
import constraints from '../../../../../../contracts/chat-model-limits.json';
import { query } from '../../../../../lib/client';
import { fieldErrorMessage, type Locale, t } from '../../../../../lib/i18n';
import {
  type ChatModelLimitFieldsFragment,
  type ChatModelLimitInput,
  ChatModelLimitsDocument,
  SetChatModelLimitDocument,
  type SetChatModelLimitMutation,
} from '../../../../../lib/ui';
import { useResource } from '../../../../../lib/useResource';
import { useCapabilities } from '../../../../components/Access';
import { useLocale } from '../../../../components/LocaleProvider';
import ResourceState from '../../../../components/ResourceState';
import { useProject } from '../../ProjectShell';
import styles from './ChatModelLimits.module.css';

const limitsTag = 'chat-model-limits';
const fields = ['promptTokens', 'responseTokens'] as const;
const roles = new Set(['analysis', 'summaries']);
const thinkingField = 'thinkingTokenBudget';
type Field = (typeof fields)[number] | typeof thinkingField;
type FieldError = SetChatModelLimitMutation['setChatModelLimit']['fieldErrors'][number];

export default function TokenLimitsPage() {
  const { locale } = useLocale();
  const { canSetLimits } = useCapabilities();
  return canSetLimits ? <TokenLimits /> : <p>{t(locale, 'access.forbidden')}</p>;
}
function TokenLimits() {
  const {
    project: { id: projectId },
    locale,
  } = useProject();
  const projectTag = `project:${projectId}`;
  const load = useCallback(
    () =>
      query(
        ChatModelLimitsDocument,
        { projectId },
        { tags: [limitsTag, projectTag], cache: false },
      ),
    [projectId, projectTag],
  );
  const { data, loading, error, reload } = useResource(load, [limitsTag, projectTag]);
  const limits = error ? undefined : data?.chatModelLimits;
  return (
    <section aria-labelledby="chat-model-limits-heading">
      <h2 id="chat-model-limits-heading">{t(locale, 'chatLimits.title')}</h2>
      <ResourceState
        locale={locale}
        loading={loading}
        error={error}
        hasData={limits !== undefined}
        retry={() => void reload()}
      />
      {limits &&
        (limits.canEdit ? (
          limits.models.length > 0 ? (
            <>
              <p>{t(locale, 'chatLimits.help')}</p>
              <div className={styles.models}>
                {limits.models.map((model) => (
                  <ModelForm
                    key={model.id}
                    locale={locale}
                    model={model}
                    projectId={projectId}
                    reload={reload}
                  />
                ))}
              </div>
            </>
          ) : (
            <p>{t(locale, 'chatLimits.empty')}</p>
          )
        ) : (
          <p>{t(locale, 'chatLimits.ownerOnly')}</p>
        ))}
    </section>
  );
}

function ModelForm({
  locale,
  model,
  projectId,
  reload,
}: {
  locale: Locale;
  model: ChatModelLimitFieldsFragment;
  projectId: string;
  reload: () => Promise<void>;
}) {
  const id = useId();
  const [draft, setDraft] = useState<Partial<Record<Field, string>>>({});
  const [errors, setErrors] = useState<FieldError[]>([]);
  const [status, setStatus] = useState<'idle' | 'saving' | 'saved' | 'failed'>('idle');
  const counting = model.counting === 'exact' ? 'exact' : 'estimated';
  const modelRoles = model.roles.filter((role) => roles.has(role));
  const savedValue = (field: Field) => String(model[field] ?? '');
  const value = (field: Field) => draft[field] ?? savedValue(field);
  const responseReserve =
    value('responseTokens') === '' ? model.maxResponseTokens : Number(value('responseTokens'));
  const sharedBudgetHint =
    model.contextTokens != null &&
    responseReserve != null &&
    Number.isInteger(responseReserve) &&
    responseReserve > 0 &&
    responseReserve < model.contextTokens &&
    (model.maxResponseTokens == null || responseReserve <= model.maxResponseTokens)
      ? t(locale, 'chatLimits.sharedBudget', {
          reserve: responseReserve.toLocaleString(locale),
          prompt: (model.contextTokens - responseReserve).toLocaleString(locale),
          total: model.contextTokens.toLocaleString(locale),
        })
      : '';
  const savedThinking =
    model.thinkingTokenBudget == null
      ? 'inherit'
      : model.thinkingTokenBudget === constraints.minThinkingTokens
        ? 'off'
        : String(model.thinkingTokenBudget);
  const thinking = draft.thinkingTokenBudget ?? savedThinking;
  const mode = thinking === 'inherit' || thinking === 'off' ? thinking : 'custom';
  const profileThinkingMax = model.maxThinkingTokenBudget ?? 0;
  const supportsNumeric =
    model.supportsThinkingBudget && profileThinkingMax >= constraints.minTokens;
  const thinkingChanged = thinking !== savedThinking;
  const thinkingMax = Math.min(
    profileThinkingMax,
    model.maxResponseTokens == null ? constraints.maxTokens : model.maxResponseTokens - 1,
    Number.isInteger(responseReserve) && responseReserve != null && responseReserve > 0
      ? responseReserve - 1
      : constraints.maxTokens,
  );
  const thinkingErrors = errors.filter((error) => error.path.at(-1) === thinkingField);
  const thinkingHints = [
    `${id}-thinking-hint`,
    ...(thinkingErrors.length ? [`${id}-thinking-error`] : []),
  ].join(' ');
  const changed = thinkingChanged || fields.some((field) => value(field) !== savedValue(field));

  function edit(field: Field, nextValue: string) {
    setDraft({ ...draft, [field]: nextValue });
    setErrors(errors.filter((error) => error.path.at(-1) !== field));
    setStatus('idle');
  }

  async function save(input: ChatModelLimitInput) {
    setStatus('saving');
    setErrors([]);
    try {
      const { setChatModelLimit: result } = await query(
        SetChatModelLimitDocument,
        { projectId, modelId: model.id, input },
        { tags: [limitsTag], notify: false },
      );
      if (result.fieldErrors.length > 0) {
        setErrors(result.fieldErrors);
        setStatus('idle');
      } else if (result.model) {
        await reload();
        setDraft({});
        setStatus('saved');
      } else {
        setStatus('failed');
      }
    } catch {
      setStatus('failed');
    }
  }

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const input: ChatModelLimitInput = {};
    const invalid: FieldError[] = [];
    const numericFields: readonly Field[] =
      mode === 'custom' && supportsNumeric ? [...fields, thinkingField] : fields;
    for (const field of numericFields) {
      const control = event.currentTarget.elements.namedItem(field);
      if (!(control instanceof HTMLInputElement)) return;
      const min = Number(control.min);
      const max = Number(control.max);
      if (!control.validity.valid) {
        invalid.push({
          path: ['input', field],
          code: 'INVALID_RANGE',
          messageKey: max < min ? 'chatLimits.thinkingNoRoom' : 'chatLimits.invalidTokens',
          params: [
            { key: 'min', value: min },
            { key: 'max', value: max },
          ],
        });
      } else if (field !== thinkingField || thinkingChanged) {
        input[field] = control.value === '' ? null : control.valueAsNumber;
      }
    }
    if (thinkingChanged && mode === 'inherit') {
      input.thinkingTokenBudget = null;
    } else if (thinkingChanged && mode === 'off' && model.supportsThinkingBudget) {
      input.thinkingTokenBudget = constraints.minThinkingTokens;
    } else if (thinkingChanged && !supportsNumeric) {
      invalid.push({
        path: ['input', thinkingField],
        code: 'UNSUPPORTED',
        messageKey: model.supportsThinkingBudget
          ? 'chatLimits.thinkingToggleOnly'
          : 'chatLimits.thinkingUnsupported',
        params: [],
      });
    }
    if (invalid.length) {
      setErrors(invalid);
    } else {
      void save(input);
    }
  }

  return (
    <form noValidate onSubmit={submit}>
      <fieldset className={styles.model} disabled={status === 'saving'}>
        <legend>{model.name}</legend>
        <p className="muted">
          {modelRoles.length > 0 && (
            <>
              {modelRoles.map((role) => t(locale, `chatLimits.role.${role}`)).join(' · ')}
              {' · '}
            </>
          )}
          {t(locale, `chatLimits.counting.${counting}`)}
        </p>
        <div className={styles.fields}>
          {fields.map((field) => {
            const fieldErrors = errors.filter((error) => error.path.at(-1) === field);
            const errorId = `${id}-${field}-error`;
            const rangeId = `${id}-${field}-range`;
            const ceiling =
              field === 'promptTokens' ? model.maxPromptTokens : model.maxResponseTokens;
            const max = ceiling ?? constraints.maxTokens;
            return (
              <div key={field}>
                <label>
                  {t(locale, `chatLimits.${field}`)}
                  <input
                    name={field}
                    type="number"
                    min={constraints.minTokens}
                    max={max}
                    step={1}
                    placeholder={t(locale, 'chatLimits.default')}
                    value={value(field)}
                    aria-invalid={fieldErrors.length > 0 || undefined}
                    aria-describedby={fieldErrors.length > 0 ? `${rangeId} ${errorId}` : rangeId}
                    onChange={(event) => edit(field, event.currentTarget.value)}
                  />
                </label>
                <small className="muted" id={rangeId}>
                  {t(locale, ceiling == null ? 'chatLimits.unknownRange' : 'chatLimits.range', {
                    min: constraints.minTokens,
                    max: max.toLocaleString(locale),
                  })}
                  {field === 'promptTokens' && sharedBudgetHint && ` ${sharedBudgetHint}`}
                </small>
                {fieldErrors.length > 0 && (
                  <p id={errorId} className="error" role="alert">
                    {fieldErrors.map((error) => fieldErrorMessage(locale, error)).join(' ')}
                  </p>
                )}
              </div>
            );
          })}
        </div>
        <div className={styles.thinking}>
          {(model.supportsThinkingBudget ||
            savedThinking !== 'inherit' ||
            thinking !== 'inherit') && (
            <label>
              {t(locale, 'chatLimits.thinkingLabel')}
              <select
                value={mode}
                aria-describedby={thinkingHints}
                aria-invalid={thinkingErrors.length > 0 || undefined}
                onChange={(event) => {
                  const nextMode = event.currentTarget.value;
                  edit(thinkingField, nextMode === 'custom' ? '' : nextMode);
                }}
              >
                <option value="inherit">{t(locale, 'chatLimits.thinkingInherit')}</option>
                {(model.supportsThinkingBudget || mode === 'off') && (
                  <option value="off" disabled={!model.supportsThinkingBudget}>
                    {t(locale, 'chatLimits.thinkingOff')}
                  </option>
                )}
                {(supportsNumeric || mode === 'custom') && (
                  <option value="custom" disabled={!supportsNumeric}>
                    {supportsNumeric
                      ? t(locale, 'chatLimits.thinkingCustom')
                      : t(locale, 'chatLimits.thinkingStale', { tokens: thinking })}
                  </option>
                )}
              </select>
            </label>
          )}
          <small className="muted" id={`${id}-thinking-hint`}>
            {model.supportsThinkingBudget ? (
              <>
                {model.defaultThinkingTokenBudget == null
                  ? t(locale, 'chatLimits.thinkingDefaultUnknown')
                  : model.defaultThinkingTokenBudget === constraints.minThinkingTokens
                    ? t(locale, 'chatLimits.thinkingDefaultOff')
                    : t(locale, 'chatLimits.thinkingDefault', {
                        tokens: model.defaultThinkingTokenBudget.toLocaleString(locale),
                      })}{' '}
                {supportsNumeric
                  ? t(locale, 'chatLimits.thinkingMax', {
                      max: profileThinkingMax.toLocaleString(locale),
                    })
                  : t(locale, 'chatLimits.thinkingToggleOnly')}
              </>
            ) : (
              t(locale, 'chatLimits.thinkingUnsupported')
            )}
          </small>
          {mode === 'custom' && supportsNumeric && (
            <div>
              <label>
                {t(locale, 'chatLimits.thinkingTokens')}
                <input
                  name={thinkingField}
                  type="number"
                  min={constraints.minTokens}
                  max={thinkingMax}
                  step={1}
                  required
                  value={thinking}
                  onChange={(event) => edit(thinkingField, event.currentTarget.value)}
                  aria-invalid={thinkingErrors.length > 0 || undefined}
                  aria-describedby={`${id}-thinking-range ${thinkingHints}`}
                />
              </label>
              <small className="muted" id={`${id}-thinking-range`}>
                {thinkingMax >= constraints.minTokens
                  ? t(locale, 'chatLimits.thinkingRange', {
                      max: thinkingMax.toLocaleString(locale),
                    })
                  : t(locale, 'chatLimits.thinkingNoRoom')}
              </small>
            </div>
          )}
          {thinkingErrors.length > 0 && (
            <p id={`${id}-thinking-error`} className="error" role="alert">
              {thinkingErrors.map((error) => fieldErrorMessage(locale, error)).join(' ')}
            </p>
          )}
        </div>
        <div className={styles.actions}>
          <button type="submit" disabled={!changed}>
            {t(locale, 'requirements.save')}
          </button>
          <button
            type="button"
            disabled={
              savedThinking === 'inherit' &&
              mode === 'inherit' &&
              fields.every((field) => value(field) === '' && model[field] == null)
            }
            onClick={() =>
              void save({ promptTokens: null, responseTokens: null, thinkingTokenBudget: null })
            }
          >
            {t(locale, 'chatLimits.restore')}
          </button>
        </div>
        {status === 'saving' && <p role="status">{t(locale, 'app.loading')}</p>}
        {status === 'saved' && <p role="status">{t(locale, 'chatLimits.saved')}</p>}
        {(status === 'failed' ||
          errors.some(
            (error) =>
              error.path.at(-1) !== thinkingField &&
              !fields.some((field) => error.path.at(-1) === field),
          )) && (
          <p className="error" role="alert">
            {t(locale, 'chatLimits.saveError')}
          </p>
        )}
      </fieldset>
    </form>
  );
}

'use client';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { type FormEvent, useId, useState } from 'react';
import { clientCache, query } from '../../../../lib/client';
import { type Locale, t } from '../../../../lib/i18n';
import {
  caseTextFields,
  type TestCaseError,
  testCaseLimits,
  validateTestCase,
} from '../../../../lib/testCaseValidation';
import {
  SaveProjectTestCaseDocument,
  type SaveTestCaseInput,
  type TestCaseCoverageInput,
  type TestCaseFieldsFragment,
  type TestCaseStepInput,
} from '../../../../lib/ui';
import { type SuggestedCase, TestCaseAssistant } from './TestCaseAssistant';
import { CaseErrors, SourceList } from './TestCaseDetails';
import { TestCaseSourcePicker } from './TestCaseSourcePicker';
import { caseHref, casesTag, sourceHref } from './testCaseResources';
import styles from './testCases.module.css';

function blankStep(id: string): TestCaseStepInput {
  return { id, action: '', expectedOutcome: '', evidence: [] };
}

export function TestCaseEditor({
  locale,
  projectId,
  coverage,
  model,
}: {
  locale: Locale;
  projectId: string;
  coverage?: TestCaseCoverageInput;
  model?: TestCaseFieldsFragment;
}) {
  const router = useRouter();
  const formId = useId();
  const [draft, setDraft] = useState<SaveTestCaseInput>(
    () =>
      model ?? {
        projectId,
        title: '',
        productRole: '',
        initialState: '',
        preconditions: '',
        steps: [blankStep('first-step')],
        passCriteria: [{ id: 'first-criterion', text: '' }],
        coverage: coverage ? [coverage] : [],
      },
  );
  const [picker, setPicker] = useState<number | 'coverage'>();
  const [errors, setErrors] = useState<TestCaseError[]>([]);
  const [failed, setFailed] = useState(false);
  const [saving, setSaving] = useState(false);
  const emptyLabel = t(locale, 'requirements.cancel');

  function updateStep(index: number, patch: Partial<TestCaseStepInput>) {
    setDraft((current) => ({
      ...current,
      steps: current.steps.map((step, position) =>
        index === position ? { ...step, ...patch } : step,
      ),
    }));
  }

  function moveStep(index: number, destination: number) {
    const steps = [...draft.steps];
    [steps[index], steps[destination]] = [steps[destination], steps[index]];
    setDraft({ ...draft, steps });
    setPicker(undefined);
  }

  function applyAssistantDraft(item: SuggestedCase) {
    setDraft((current) => ({
      ...current,
      title: item.title,
      productRole: item.role,
      initialState: item.initialState,
      preconditions: item.preconditions,
      steps: item.steps.map((step) => ({
        id: crypto.randomUUID(),
        action: step.action,
        expectedOutcome: step.expectation,
        evidence: step.citations.map(({ requirementId, version, start, end }) => ({
          requirementId,
          version,
          start,
          end,
        })),
      })),
      passCriteria: (item.passCriteria.length ? item.passCriteria : ['']).map((text) => ({
        id: crypto.randomUUID(),
        text,
      })),
    }));
    setErrors([]);
  }

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const invalid = validateTestCase(draft);
    setErrors(invalid);
    setFailed(false);
    if (invalid.length) return;
    setSaving(true);
    try {
      const { saveTestCase } = await query(
        SaveProjectTestCaseDocument,
        { input: draft },
        { tags: [casesTag(projectId)], notify: false },
      );
      setErrors(saveTestCase.fieldErrors);
      if (saveTestCase.testCase) {
        clientCache.invalidate([casesTag(projectId)]);
        router.replace(caseHref(projectId, { id: saveTestCase.testCase.id }));
      }
    } catch {
      setFailed(true);
    } finally {
      setSaving(false);
    }
  }

  const invalid = (...path: string[]) =>
    errors.some((error) => error.path.join('.') === ['input', ...path].join('.')) || undefined;
  return (
    <>
      {!model && (
        <TestCaseAssistant
          key={JSON.stringify([projectId, coverage?.requirementId, locale])}
          projectId={projectId}
          locale={locale}
          requirementId={coverage ? String(coverage.requirementId) : undefined}
          citationHref={(citation) => sourceHref(projectId, citation)}
          onUseDraft={applyAssistantDraft}
        />
      )}
      <form className="card" onSubmit={(event) => void save(event)}>
        <h3>{t(locale, model ? 'testCases.edit' : 'testCases.create')}</h3>
        <CaseErrors locale={locale} errors={errors} failed={failed} />
        <fieldset className={styles.editor} disabled={saving}>
          {caseTextFields.map((field) => (
            <label key={field} htmlFor={`${formId}-${field}`}>
              {t(locale, `testCases.${field}`)}
              {field === 'title' || field === 'productRole' ? (
                <input
                  id={`${formId}-${field}`}
                  value={draft[field]}
                  aria-invalid={invalid(field)}
                  onChange={(event) => setDraft({ ...draft, [field]: event.currentTarget.value })}
                />
              ) : (
                <textarea
                  id={`${formId}-${field}`}
                  value={draft[field]}
                  aria-invalid={invalid(field)}
                  onChange={(event) => setDraft({ ...draft, [field]: event.currentTarget.value })}
                />
              )}
            </label>
          ))}
          <h4>{t(locale, 'testCases.steps')}</h4>
          {draft.steps.map((step, index) => {
            const number = index + 1;
            return (
              <fieldset key={String(step.id)}>
                <legend>{t(locale, 'testCases.step', { number })}</legend>
                <label>
                  {t(locale, 'testCases.action')}
                  <textarea
                    aria-invalid={invalid('steps', String(index), 'action')}
                    value={step.action}
                    onChange={(event) => updateStep(index, { action: event.currentTarget.value })}
                  />
                </label>
                <label>
                  {t(locale, 'testCases.expectedOutcome')}
                  <textarea
                    aria-invalid={invalid('steps', String(index), 'expectedOutcome')}
                    value={step.expectedOutcome}
                    onChange={(event) =>
                      updateStep(index, { expectedOutcome: event.currentTarget.value })
                    }
                  />
                </label>
                <SourceList
                  projectId={projectId}
                  locale={locale}
                  sources={step.evidence}
                  remove={(i) =>
                    updateStep(index, { evidence: step.evidence.filter((_, n) => n !== i) })
                  }
                />
                {picker === index ? (
                  <TestCaseSourcePicker
                    projectId={projectId}
                    locale={locale}
                    purpose="EVIDENCE"
                    disabledSources={step.evidence}
                    onClose={() => setPicker(undefined)}
                    choosePassage={(ref) => {
                      updateStep(index, { evidence: [...step.evidence, ref] });
                      setPicker(undefined);
                    }}
                  />
                ) : (
                  <button
                    type="button"
                    disabled={step.evidence.length >= testCaseLimits.evidence}
                    onClick={() => setPicker(index)}
                  >
                    {t(locale, 'testCases.addEvidence')}
                  </button>
                )}
                <button
                  type="button"
                  disabled={index === 0}
                  onClick={() => moveStep(index, index - 1)}
                >
                  {t(locale, 'testCases.moveUp', { number })}
                </button>
                <button
                  type="button"
                  disabled={index === draft.steps.length - 1}
                  onClick={() => moveStep(index, index + 1)}
                >
                  {t(locale, 'testCases.moveDown', { number })}
                </button>
                <button
                  type="button"
                  disabled={draft.steps.length === 1}
                  onClick={() => {
                    setPicker(undefined);
                    setDraft({
                      ...draft,
                      steps: draft.steps.filter((_, position) => position !== index),
                    });
                  }}
                >
                  {t(locale, 'testCases.removeStep', { number })}
                </button>
              </fieldset>
            );
          })}
          <button
            type="button"
            disabled={draft.steps.length >= testCaseLimits.steps}
            onClick={() =>
              setDraft({ ...draft, steps: [...draft.steps, blankStep(crypto.randomUUID())] })
            }
          >
            {t(locale, 'testCases.addStep')}
          </button>
          <h4>{t(locale, 'testCases.passCriteria')}</h4>
          {draft.passCriteria.map((criterion, index) => (
            <div key={String(criterion.id)}>
              <label>
                {t(locale, 'testCases.criterion')}
                <textarea
                  aria-invalid={invalid('passCriteria', String(index), 'text')}
                  value={criterion.text}
                  onChange={(event) => {
                    const text = event.currentTarget.value;
                    setDraft({
                      ...draft,
                      passCriteria: draft.passCriteria.map((item, position) =>
                        position === index ? { ...item, text } : item,
                      ),
                    });
                  }}
                />
              </label>
              <button
                type="button"
                disabled={draft.passCriteria.length === 1}
                onClick={() =>
                  setDraft({
                    ...draft,
                    passCriteria: draft.passCriteria.filter((_, position) => position !== index),
                  })
                }
              >
                {t(locale, 'testCases.removeCriterion', { number: index + 1 })}
              </button>
            </div>
          ))}
          <button
            type="button"
            disabled={draft.passCriteria.length >= testCaseLimits.passCriteria}
            onClick={() =>
              setDraft({
                ...draft,
                passCriteria: [...draft.passCriteria, { id: crypto.randomUUID(), text: '' }],
              })
            }
          >
            {t(locale, 'testCases.addCriterion')}
          </button>
          <h4>{t(locale, 'testCases.coverage')}</h4>
          <SourceList
            projectId={projectId}
            locale={locale}
            sources={draft.coverage}
            remove={(index) =>
              setDraft({
                ...draft,
                coverage: draft.coverage.filter((_, position) => position !== index),
              })
            }
          />
          {picker === 'coverage' ? (
            <TestCaseSourcePicker
              projectId={projectId}
              locale={locale}
              purpose="COVERAGE"
              disabledSources={draft.coverage}
              onClose={() => setPicker(undefined)}
              chooseCoverage={(ref) => {
                setDraft({ ...draft, coverage: [...draft.coverage, ref] });
                setPicker(undefined);
              }}
            />
          ) : (
            <button
              type="button"
              disabled={draft.coverage.length >= testCaseLimits.coverage}
              onClick={() => setPicker('coverage')}
            >
              {t(locale, 'testCases.addCoverage')}
            </button>
          )}
        </fieldset>
        <p>
          <button type="submit" disabled={saving}>
            {t(locale, saving ? 'app.loading' : 'requirements.save')}
          </button>{' '}
          <Link href={caseHref(projectId, { id: model?.id })}>{emptyLabel}</Link>
        </p>
      </form>
    </>
  );
}

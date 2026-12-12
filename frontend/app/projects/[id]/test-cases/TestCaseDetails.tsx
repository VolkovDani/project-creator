'use client';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useEffect, useState } from 'react';
import { clientCache, query } from '../../../../lib/client';
import { fieldErrorMessage, type Locale, t } from '../../../../lib/i18n';
import type { TestCaseError } from '../../../../lib/testCaseValidation';
import {
  AttachProjectTestCaseDocument,
  type TestCaseCoverageInput,
  type TestCaseFieldsFragment,
} from '../../../../lib/ui';
import { useCapabilities } from '../../../components/Access';
import { RequirementLabel } from '../RequirementIdentifiers';
import { caseFieldAnchor } from './impact/impactHref';
import { TestCaseAssistant } from './TestCaseAssistant';
import { caseHref, casesTag, sourceHref } from './testCaseResources';
import styles from './testCases.module.css';

export function TestCaseDetails({
  locale,
  model,
  attach,
}: {
  locale: Locale;
  model: TestCaseFieldsFragment;
  attach?: TestCaseCoverageInput;
}) {
  const { canEdit } = useCapabilities();
  const router = useRouter();
  const [saving, setSaving] = useState(false);
  const [failed, setFailed] = useState(false);
  const [errors, setErrors] = useState<TestCaseError[]>([]);
  const { projectId, id, revision, title, productRole, initialState, preconditions } = model;
  useEffect(() => {
    const hash = window.location.hash.slice(1);
    if (!hash.startsWith(caseFieldAnchor(''))) return;
    try {
      const field = document.getElementById(decodeURIComponent(hash));
      field?.scrollIntoView();
      field?.focus({ preventScroll: true });
    } catch {
      // Ignore malformed anchors in shared links.
    }
  }, []);
  async function saveAttachment() {
    if (!attach) return;
    setSaving(true);
    setFailed(false);
    setErrors([]);
    try {
      const { attachTestCase } = await query(
        AttachProjectTestCaseDocument,
        { input: { projectId, id, revision, coverage: attach } },
        { tags: [casesTag(projectId)], notify: false },
      );
      setErrors(attachTestCase.fieldErrors);
      if (attachTestCase.testCase) {
        clientCache.invalidate([casesTag(projectId)]);
        router.replace(caseHref(projectId, { id }));
      }
    } catch {
      setFailed(true);
    } finally {
      setSaving(false);
    }
  }
  return (
    <article className="card">
      <h3>{title}</h3>
      {canEdit && (
        <p>
          <Link href={caseHref(projectId, { id, mode: 'edit' })}>
            {t(locale, 'testCases.edit')}
          </Link>
        </p>
      )}
      {canEdit && attach && (
        <>
          <p>
            <SourceLink projectId={projectId} locale={locale} source={attach} />
          </p>
          <button type="button" disabled={saving} onClick={() => void saveAttachment()}>
            {t(locale, 'testCases.attachAction')}
          </button>
          <CaseErrors locale={locale} errors={errors} failed={failed} />
        </>
      )}
      <dl className={styles.fields}>
        {Object.entries({ productRole, initialState, preconditions }).map(([field, value]) => (
          <div key={field}>
            <dt>{t(locale, `testCases.${field}`)}</dt>
            <dd className="user-content">{value}</dd>
          </div>
        ))}
      </dl>
      <h4>{t(locale, 'testCases.steps')}</h4>
      <ol className={styles.steps}>
        {model.steps.map((step) => (
          <li key={step.id}>
            <dl className={styles.fields}>
              <div>
                <dt>{t(locale, 'testCases.action')}</dt>
                <dd
                  className="user-content"
                  id={caseFieldAnchor(`action:${step.id}`)}
                  tabIndex={-1}
                >
                  {step.action}
                </dd>
              </div>
              <div>
                <dt>{t(locale, 'testCases.expectedOutcome')}</dt>
                <dd
                  className="user-content"
                  id={caseFieldAnchor(`expectation:${step.id}`)}
                  tabIndex={-1}
                >
                  {step.expectedOutcome}
                </dd>
              </div>
            </dl>
            {step.evidence.length > 0 && (
              <>
                <h5>{t(locale, 'testCases.evidence')}</h5>
                <SourceList projectId={projectId} locale={locale} sources={step.evidence} />
              </>
            )}
          </li>
        ))}
      </ol>
      <h4>{t(locale, 'testCases.passCriteria')}</h4>
      <ul>
        {model.passCriteria.map((criterion) => (
          <li
            className="user-content"
            id={caseFieldAnchor(`criterion:${criterion.id}`)}
            key={criterion.id}
            tabIndex={-1}
          >
            {criterion.text}
          </li>
        ))}
      </ul>
      {model.coverage.length > 0 && (
        <>
          <h4>{t(locale, 'testCases.coverage')}</h4>
          <SourceList projectId={projectId} locale={locale} sources={model.coverage} />
        </>
      )}
      <TestCaseAssistant
        key={JSON.stringify([projectId, id, revision, locale])}
        projectId={projectId}
        locale={locale}
        caseId={id}
        citationHref={(citation) => sourceHref(projectId, citation)}
      />
    </article>
  );
}

export function SourceLink({
  projectId,
  source,
  locale,
}: {
  projectId: string;
  source: TestCaseCoverageInput;
  locale: Locale;
}) {
  const key = source.version == null ? 'testCases.sourceLink' : 'testCases.sourceLinkVersion';
  return (
    <Link href={sourceHref(projectId, source)}>
      <RequirementLabel
        projectId={projectId}
        id={String(source.requirementId)}
        format={(id) => t(locale, key, { id, version: source.version ?? '' })}
      />
    </Link>
  );
}

export function SourceList({
  projectId,
  locale,
  sources,
  remove,
}: {
  projectId: string;
  locale: Locale;
  sources: TestCaseCoverageInput[];
  remove?: (index: number) => void;
}) {
  if (!sources.length) return null;
  return (
    <ul>
      {sources.map((source, index) => (
        <li key={sourceHref(projectId, source)}>
          <SourceLink projectId={projectId} locale={locale} source={source} />
          {remove && (
            <>
              {' '}
              <button type="button" onClick={() => remove(index)}>
                <RequirementLabel
                  projectId={projectId}
                  id={String(source.requirementId)}
                  format={(id) => t(locale, 'testCases.removeSource', { id })}
                />
              </button>
            </>
          )}
        </li>
      ))}
    </ul>
  );
}

export function CaseErrors({
  errors,
  locale,
  failed,
}: {
  errors: TestCaseError[];
  locale: Locale;
  failed: boolean;
}) {
  if (failed)
    return (
      <p className="error" role="alert">
        {t(locale, 'testCases.saveError')}
      </p>
    );
  return errors.length > 0 ? (
    <ul className="error" role="alert">
      {errors.map((error) => (
        <li key={JSON.stringify([error.path, error.code])}>{fieldErrorMessage(locale, error)}</li>
      ))}
    </ul>
  ) : null;
}

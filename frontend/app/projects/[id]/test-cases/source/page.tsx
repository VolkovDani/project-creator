'use client';
import Link from 'next/link';
import { useSearchParams } from 'next/navigation';
import { useState } from 'react';
import { clientCache, query } from '../../../../../lib/client';
import {
  SetEffectiveRequirementDocument,
  type TestCaseCoverageInput,
} from '../../../../../lib/generated';
import { type Locale, t } from '../../../../../lib/i18n';
import type { TestCaseError } from '../../../../../lib/testCaseValidation';
import ResourceState from '../../../../components/ResourceState';
import { MatchedText } from '../../MatchedText';
import { useProject } from '../../ProjectShell';
import { impactHref } from '../impact/impactHref';
import { CaseErrors } from '../TestCaseDetails';
import {
  caseHref,
  casesTag,
  coverageFromParams,
  eligibleEvidence,
  sourceHref,
  useCaseSource,
} from '../testCaseResources';

export default function TestCaseSourcePage() {
  const { project, locale } = useProject();
  const ref = coverageFromParams(useSearchParams());
  return (
    <section>
      <h2>{t(locale, 'testCases.source')}</h2>
      <p>
        <Link href={caseHref(project.id)}>{t(locale, 'testCases.list')}</Link>
      </p>
      {ref ? (
        <RequirementSource
          key={JSON.stringify(ref)}
          projectId={project.id}
          locale={locale}
          refData={ref}
        />
      ) : (
        <p>{t(locale, 'testCases.sourceUnavailable')}</p>
      )}
    </section>
  );
}

function RequirementSource({
  projectId,
  locale,
  refData,
}: {
  projectId: string;
  locale: Locale;
  refData: TestCaseCoverageInput;
}) {
  const requirementId = String(refData.requirementId);
  const { data, error, loading, reload } = useCaseSource(
    projectId,
    requirementId,
    refData.version ?? undefined,
  );
  const [saving, setSaving] = useState(false);
  const [failed, setFailed] = useState(false);
  const [errors, setErrors] = useState<TestCaseError[]>([]);
  const source = error ? undefined : data?.testCaseSource;
  const revision =
    refData.version == null ? (source?.effective ?? source?.revision) : source?.revision;
  const { start, end } = refData;
  const highlight =
    revision &&
    start != null &&
    end != null &&
    start >= 0 &&
    end > start &&
    end <= Array.from(revision.text).length
      ? { start, end }
      : undefined;
  const base = `/projects/${encodeURIComponent(projectId)}`;
  const requirement = encodeURIComponent(requirementId);

  async function activate() {
    if (!source || !revision?.classificationRevision) return;
    setSaving(true);
    setErrors([]);
    setFailed(false);
    try {
      const { setEffectiveRequirementRevision } = await query(
        SetEffectiveRequirementDocument,
        {
          input: {
            projectId,
            requirementId,
            version: revision.version,
            classificationRevision: revision.classificationRevision,
            expectedClassificationRevision: source.effective?.classificationRevision ?? 0,
            expectedActivationRevision: source.activationRevision,
          },
        },
        { tags: [casesTag(projectId)], notify: false },
      );
      setErrors(setEffectiveRequirementRevision.fieldErrors);
      if (setEffectiveRequirementRevision.source) clientCache.invalidate([casesTag(projectId)]);
    } catch {
      setFailed(true);
    } finally {
      setSaving(false);
    }
  }

  return (
    <>
      <ResourceState
        locale={locale}
        loading={loading}
        error={error}
        hasData={source != null}
        retry={() => void reload()}
      />
      {!loading && !error && !source && <p>{t(locale, 'testCases.sourceUnavailable')}</p>}
      {source && (
        <article className="card">
          <p>
            <Link
              href={`${base}/requirements?requirement=${requirement}#requirement-${requirement}`}
            >
              {t(locale, 'testCases.requirement')}
            </Link>
          </p>
          {source.archived && <p>{t(locale, 'testCases.archivedSource')}</p>}
          {source.effective ? (
            <p>
              {source.effective.version === revision?.version ? (
                t(locale, 'testCases.effective')
              ) : (
                <Link
                  href={sourceHref(projectId, { requirementId, version: source.effective.version })}
                >
                  {t(locale, 'testCases.effective')}
                </Link>
              )}
              {' · '}
              {source.effective.version}
            </p>
          ) : (
            <p>{t(locale, 'testCases.effectiveUnknown')}</p>
          )}
          {source.currentVersion !== revision?.version && (
            <p>
              <Link href={sourceHref(projectId, { requirementId, version: source.currentVersion })}>
                {t(locale, 'testCases.current')}
              </Link>
            </p>
          )}
          {!source.archived &&
            source.activationRevision > 1 &&
            source.effective &&
            source.effective.version === revision?.version && (
              <p>
                <Link href={impactHref(projectId, requirementId)}>
                  {t(locale, 'caseImpact.title')}
                </Link>
              </p>
            )}
          {revision ? (
            <>
              <h3>{t(locale, 'testCases.sourceRevision', { version: revision.version })}</h3>
              {revision.semanticType && revision.representationType && (
                <p className="muted">
                  {t(locale, `classification.${revision.semanticType}`)}
                  {' · '}
                  {t(locale, `classification.${revision.representationType}`)}
                </p>
              )}
              {(start != null || end != null) && !highlight && (
                <p>{t(locale, 'testCases.rangeUnavailable')}</p>
              )}
              <p className="user-content">
                <MatchedText
                  projectId={projectId}
                  locale={locale}
                  text={revision.text}
                  matches={[]}
                  highlight={highlight}
                />
              </p>
              {!source.archived &&
                source.effective?.version !== revision.version &&
                eligibleEvidence(revision) && (
                  <button
                    type="button"
                    disabled={saving || loading}
                    onClick={() => void activate()}
                  >
                    {t(locale, 'testCases.setEffective')}
                  </button>
                )}
              <CaseErrors locale={locale} errors={errors} failed={failed} />
            </>
          ) : (
            <p>{t(locale, 'testCases.sourceUnavailable')}</p>
          )}
        </article>
      )}
    </>
  );
}

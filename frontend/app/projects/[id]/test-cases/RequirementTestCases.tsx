'use client';
import Link from 'next/link';
import { type RefObject, useEffect, useState } from 'react';
import type { TestCaseCoverageInput } from '../../../../lib/generated';
import { type Locale, t } from '../../../../lib/i18n';
import { useCapabilities } from '../../../components/Access';
import ResourceState from '../../../components/ResourceState';
import { impactHref } from './impact/impactHref';
import { TestCaseList } from './TestCaseList';
import { caseHref, sourceHref, sourceSelection, useCaseSource } from './testCaseResources';

export function RequirementPassageActions({
  original,
  text,
  projectId,
  requirementId,
  version,
  locale,
}: {
  original: RefObject<HTMLElement | null>;
  text: string;
  projectId: string;
  requirementId: string;
  version: number;
  locale: Locale;
}) {
  const { canEdit } = useCapabilities();
  const [range, setRange] = useState<{ start: number; end: number }>();
  useEffect(() => {
    if (!canEdit) return;
    function update() {
      const element = original.current?.querySelector<HTMLElement>('[data-glossary-text]');
      setRange(element ? sourceSelection(element, text) : undefined);
    }
    document.addEventListener('selectionchange', update);
    return () => document.removeEventListener('selectionchange', update);
  }, [canEdit, original, text]);
  return canEdit && range ? (
    <SelectedPassage
      projectId={projectId}
      locale={locale}
      coverage={{ requirementId, version, ...range }}
    />
  ) : null;
}

function SelectedPassage({
  projectId,
  locale,
  coverage,
}: {
  projectId: string;
  locale: Locale;
  coverage: TestCaseCoverageInput;
}) {
  const { data, error } = useCaseSource(
    projectId,
    String(coverage.requirementId),
    coverage.version ?? undefined,
  );
  const source = error ? undefined : data?.testCaseSource;
  if (!source || source.archived || source.revision?.semanticType !== 'business_requirement')
    return null;
  return <CaseActions locale={locale} projectId={projectId} coverage={coverage} />;
}

export function RequirementTestCases({
  projectId,
  requirementId,
  locale,
  onCount,
}: {
  projectId: string;
  requirementId: string;
  locale: Locale;
  onCount?: (count: string | undefined) => void;
}) {
  const { canEdit } = useCapabilities();
  const { data, error, loading, reload } = useCaseSource(projectId, requirementId);
  const source = error ? undefined : data?.testCaseSource;
  useEffect(() => {
    if (!source && !loading) onCount?.(undefined);
  }, [source, loading, onCount]);
  return (
    <>
      <ResourceState
        locale={locale}
        loading={loading}
        error={error}
        hasData={source != null}
        retry={() => void reload()}
      />
      {source && (
        <>
          {source.effective ? (
            <p>
              <Link
                href={sourceHref(projectId, { requirementId, version: source.effective.version })}
              >
                {t(locale, 'testCases.effective')}
              </Link>
              {' · '}
              {source.effective.version}
            </p>
          ) : (
            <p>{t(locale, 'testCases.effectiveUnknown')}</p>
          )}
          <p>
            <Link href={sourceHref(projectId, { requirementId, version: source.currentVersion })}>
              {t(locale, 'testCases.current')}
            </Link>
          </p>
          {canEdit && !source.archived && source.effective && source.activationRevision > 1 && (
            <p>
              <Link href={impactHref(projectId, requirementId)}>
                {t(locale, 'caseImpact.title')}
              </Link>
            </p>
          )}
          {canEdit &&
            !source.archived &&
            (source.effective ?? source.revision)?.semanticType === 'business_requirement' && (
              <CaseActions locale={locale} projectId={projectId} coverage={{ requirementId }} />
            )}
          <TestCaseList
            projectId={projectId}
            requirementId={requirementId}
            locale={locale}
            onCount={onCount}
          />
        </>
      )}
    </>
  );
}

function CaseActions({
  coverage,
  projectId,
  locale,
}: {
  coverage: TestCaseCoverageInput;
  projectId: string;
  locale: Locale;
}) {
  return (
    <ul>
      <li>
        <Link
          href={caseHref(projectId, { mode: 'create', coverage })}
          onMouseDown={(event) => coverage.start != null && event.preventDefault()}
        >
          {t(locale, 'testCases.create')}
        </Link>
      </li>
      <li>
        <Link
          href={caseHref(projectId, { mode: 'attach', coverage })}
          onMouseDown={(event) => coverage.start != null && event.preventDefault()}
        >
          {t(locale, 'testCases.attach')}
        </Link>
      </li>
    </ul>
  );
}

'use client';
import Link from 'next/link';
import { useRouter, useSearchParams } from 'next/navigation';
import { useCallback, useEffect, useId, useRef, useState } from 'react';
import { clientCache, query } from '../../../../../lib/client';
import { type Locale, t } from '../../../../../lib/i18n';
import { requirementURL } from '../../../../../lib/rag';
import {
  DecideTestCaseImpactEditDocument,
  StartTestCaseImpactDocument,
  type TestCaseImpactDecision,
  TestCaseImpactDocument,
  type TestCaseImpactReportFieldsFragment,
} from '../../../../../lib/ui';
import { useResource } from '../../../../../lib/useResource';
import { useCapabilities } from '../../../../components/Access';
import ResourceState from '../../../../components/ResourceState';
import { useProject } from '../../ProjectShell';
import { RequirementLabel } from '../../RequirementIdentifiers';
import { caseHref, casesTag, sourceHref } from '../testCaseResources';
import caseStyles from '../testCases.module.css';
import styles from './impact.module.css';
import { caseFieldAnchor, impactHref } from './impactHref';

type Report = TestCaseImpactReportFieldsFragment;
type Edit = Report['edits'][number];
type ScanStatus = 'unavailable' | 'stale' | 'failed';
type DecisionStatus =
  | 'applied'
  | 'rejected'
  | 'already_decided'
  | 'stale_case'
  | 'stale_source'
  | 'failed';
const decisionStatuses: ReadonlySet<string> = new Set([
  'applied',
  'rejected',
  'already_decided',
  'stale_case',
  'stale_source',
]);
const impactTag = (projectId: string) => `project:${projectId}:test-case-impact`;
const reportTags = (projectId: string) => [
  impactTag(projectId),
  casesTag(projectId),
  `project:${projectId}:requirements`,
  `project:${projectId}`,
];

export default function TestCaseImpactPage() {
  const { project, locale } = useProject();
  const params = useSearchParams();
  const requirementId = params.get('requirement');
  const reportId = params.get('report');
  return (
    <section aria-labelledby="test-case-impact-heading">
      <h2 id="test-case-impact-heading">{t(locale, 'caseImpact.title')}</h2>
      <p>{t(locale, 'caseImpact.help')}</p>
      {requirementId ? (
        <>
          <p>
            <Link href={requirementURL(project.id, requirementId)}>
              {t(locale, 'testCases.requirement')}
            </Link>
          </p>
          <ImpactReview
            key={requirementId}
            projectId={project.id}
            requirementId={requirementId}
            reportId={reportId}
            locale={locale}
          />
        </>
      ) : (
        <p>{t(locale, 'caseImpact.missingRequirement')}</p>
      )}
    </section>
  );
}

function ImpactReview({
  projectId,
  requirementId,
  reportId,
  locale,
}: {
  projectId: string;
  requirementId: string;
  reportId: string | null;
  locale: Locale;
}) {
  const { canEdit } = useCapabilities();
  const router = useRouter();
  const [busy, setBusy] = useState(false);
  const [status, setStatus] = useState<ScanStatus>();
  const controller = useRef<AbortController | null>(null);
  useEffect(() => () => controller.current?.abort(), []);

  async function start() {
    if (controller.current) return;
    const request = new AbortController();
    controller.current = request;
    setBusy(true);
    setStatus(undefined);
    try {
      const { startTestCaseImpact: result } = await query(
        StartTestCaseImpactDocument,
        { projectId, requirementId, locale },
        { tags: [impactTag(projectId)], notify: false, signal: request.signal },
      );
      if (request.signal.aborted) return;
      if (result.status === 'ready' && result.report?.requirementId === requirementId) {
        clientCache.invalidate([impactTag(projectId)]);
        router.replace(impactHref(projectId, requirementId, result.report.id));
      } else {
        setStatus(
          result.status === 'unavailable' || result.status === 'stale' ? result.status : 'failed',
        );
      }
    } catch {
      if (!request.signal.aborted) setStatus('failed');
    } finally {
      controller.current = null;
      if (!request.signal.aborted) setBusy(false);
    }
  }

  return (
    <>
      {canEdit && (
        <button type="button" disabled={busy} onClick={() => void start()}>
          {t(locale, 'caseImpact.start')}
        </button>
      )}
      {busy && <p role="status">{t(locale, 'caseImpact.scanning')}</p>}
      {status && (
        <p role="alert" className="error">
          {t(locale, `caseImpact.scan.${status}`)}
        </p>
      )}
      {reportId && (
        <ImpactReport
          key={reportId}
          projectId={projectId}
          requirementId={requirementId}
          reportId={reportId}
          locale={locale}
        />
      )}
    </>
  );
}

function ImpactReport({
  projectId,
  requirementId,
  reportId,
  locale,
}: {
  projectId: string;
  requirementId: string;
  reportId: string;
  locale: Locale;
}) {
  const load = useCallback(
    () =>
      query(TestCaseImpactDocument, { projectId, id: reportId }, { tags: reportTags(projectId) }),
    [projectId, reportId],
  );
  const { data, error, loading, reload } = useResource(load, reportTags(projectId));
  const report =
    !error && data?.testCaseImpact?.requirementId === requirementId ? data.testCaseImpact : null;
  return (
    <>
      <ResourceState
        locale={locale}
        loading={loading}
        error={error}
        hasData={report != null}
        retry={() => void reload()}
      />
      {!loading && !error && !report && <p>{t(locale, 'caseImpact.notFound')}</p>}
      {report && (
        <>
          <h3>
            {t(locale, 'caseImpact.versions', {
              previous: report.previousVersion,
              effective: report.effectiveVersion,
            })}
          </h3>
          {report.incomplete && <p role="status">{t(locale, 'caseImpact.incomplete')}</p>}
          <div className={styles.comparison}>
            <CaseList
              title={t(locale, 'caseImpact.examined')}
              rows={report.examined}
              projectId={projectId}
              locale={locale}
            />
            <CaseList
              title={t(locale, 'caseImpact.candidates')}
              rows={report.candidates}
              projectId={projectId}
              locale={locale}
            />
          </div>
          <h3>{t(locale, 'caseImpact.edits')}</h3>
          {report.edits.length === 0 && <p>{t(locale, 'caseImpact.emptyEdits')}</p>}
          {report.edits.map((edit) => (
            <ImpactEdit
              key={edit.id}
              edit={edit}
              projectId={projectId}
              reportId={reportId}
              locale={locale}
            />
          ))}
        </>
      )}
    </>
  );
}

function CaseList({
  title,
  rows,
  projectId,
  locale,
}: {
  title: string;
  rows: Report['examined'];
  projectId: string;
  locale: Locale;
}) {
  return (
    <div>
      <h4>{title}</h4>
      {rows.length ? (
        <ul>
          {rows.map((row) => (
            <li key={row.id}>
              <Link href={caseHref(projectId, { id: row.id })}>{row.title}</Link>
            </li>
          ))}
        </ul>
      ) : (
        <p>{t(locale, 'caseImpact.emptyCases')}</p>
      )}
    </div>
  );
}

function ImpactEdit({
  edit,
  projectId,
  reportId,
  locale,
}: {
  edit: Edit;
  projectId: string;
  reportId: string;
  locale: Locale;
}) {
  const { canEdit } = useCapabilities();
  const label = useId();
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<DecisionStatus>();
  const storedDecision = edit.decision?.toLowerCase();
  const status =
    storedDecision === 'approve' ? 'applied' : storedDecision === 'reject' ? 'rejected' : result;
  const done = status === 'applied' || status === 'rejected' || status === 'already_decided';
  const stale = status === 'stale_case' || status === 'stale_source';
  const field = edit.fieldId.split(':', 1)[0];
  const fieldKey =
    field === 'action' || field === 'expectation' || field === 'criterion'
      ? `caseImpact.field.${field}`
      : 'caseImpact.field';

  async function decide(decision: TestCaseImpactDecision) {
    setBusy(true);
    try {
      const { decideTestCaseImpactEdit } = await query(
        DecideTestCaseImpactEditDocument,
        { projectId, reportId, editId: edit.id, decision },
        { tags: [impactTag(projectId)], notify: false },
      );
      const outcome = decideTestCaseImpactEdit.status;
      setResult(decisionStatuses.has(outcome) ? (outcome as DecisionStatus) : 'failed');
      if (outcome === 'applied' || outcome === 'rejected' || outcome === 'already_decided')
        clientCache.invalidate([impactTag(projectId), casesTag(projectId)]);
    } catch {
      setResult('failed');
    } finally {
      setBusy(false);
    }
  }

  return (
    <article aria-labelledby={label} className="card">
      <h4 id={label}>
        <Link
          href={`${caseHref(projectId, { id: edit.caseId })}#${encodeURIComponent(caseFieldAnchor(edit.fieldId))}`}
        >
          {edit.caseTitle}
        </Link>
      </h4>
      <p>{t(locale, fieldKey, { id: edit.fieldId })}</p>
      <dl className={caseStyles.fields}>
        {(['before', 'after', 'role', 'state', 'preconditions', 'reason'] as const).map((field) => (
          <div key={field}>
            <dt>{t(locale, `caseImpact.${field}`)}</dt>
            <dd className="user-content">{edit[field]}</dd>
          </div>
        ))}
      </dl>
      {edit.citations.length > 0 && (
        <>
          <h5>{t(locale, 'caseImpact.sources')}</h5>
          <ul>
            {edit.citations.map((citation) => {
              const href = sourceHref(projectId, citation);
              return (
                <li key={href}>
                  <Link href={href}>{citation.quote}</Link>
                  {' · '}
                  <RequirementLabel
                    projectId={projectId}
                    id={citation.requirementId}
                    assignedOnly
                    format={(id) => `${id} · `}
                  />
                  {t(locale, 'caseImpact.source', { version: citation.version })}
                </li>
              );
            })}
          </ul>
        </>
      )}
      {canEdit && !done && (
        <div className={styles.actions}>
          <button type="button" disabled={busy || stale} onClick={() => void decide('APPROVE')}>
            {t(locale, 'caseImpact.approve')}
          </button>
          <button type="button" disabled={busy} onClick={() => void decide('REJECT')}>
            {t(locale, 'caseImpact.reject')}
          </button>
        </div>
      )}
      {status && (
        <p role={done ? 'status' : 'alert'} className={done ? undefined : 'error'}>
          {t(locale, `caseImpact.decision.${status}`)}
        </p>
      )}
    </article>
  );
}

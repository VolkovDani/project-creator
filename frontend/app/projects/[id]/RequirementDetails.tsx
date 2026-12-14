'use client';
import {
  type ComponentProps,
  type ReactNode,
  type Ref,
  useId,
  useRef,
  useState,
  useSyncExternalStore,
} from 'react';
import { type Locale, t } from '../../../lib/i18n';
import { useInvalidation } from '../../../lib/live';
import Group from '../../components/Group';
import ClassificationCard from './classification/ClassificationCard';
import ClassificationHistory from './classification/ClassificationHistory';
import GlossaryOriginal from './GlossaryOriginal';
import RequirementRevisionHistory from './RequirementRevisionHistory';
import RequirementSummary from './RequirementSummary';
import RequirementSummaryProvenance from './RequirementSummaryProvenance';
import { RequirementPassageActions, RequirementTestCases } from './test-cases/RequirementTestCases';
import { sourceTags } from './test-cases/testCaseResources';

type Props = {
  row: {
    id: string;
    identifier?: string | null;
    text: string;
    version: number;
    createdAt: string;
    updatedAt: string;
    archivedAt?: string | null;
  };
  projectId: string;
  projectName: string;
  locale: Locale;
  articleRef: Ref<HTMLElement>;
  children: ReactNode;
  summaryProps?: Pick<
    ComponentProps<typeof RequirementSummary>,
    'summary' | 'loadFailure' | 'loading' | 'refresh'
  >;
  highlight?: { start: number; end: number };
  mentionChanged?: boolean;
};

const subscribeToHydration = () => () => {};

function MetadataDate({ value, locale }: { value: string; locale: Locale }) {
  const hydrated = useSyncExternalStore(
    subscribeToHydration,
    () => true,
    () => false,
  );
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return (
    <time dateTime={value}>
      {hydrated ? date.toLocaleString(locale, { dateStyle: 'medium', timeStyle: 'medium' }) : value}
    </time>
  );
}

export default function RequirementDetails({
  row,
  projectId,
  projectName,
  locale,
  articleRef,
  children,
  summaryProps,
  highlight,
  mentionChanged,
}: Props) {
  const heading = useId();
  const original = useRef<HTMLElement>(null);
  const { id, text, version, createdAt, updatedAt, archivedAt } = row;
  const source = { projectId, requirementId: id, original: text, locale };
  const summary = summaryProps?.summary;
  // Retain results when lazy panels unmount. An invalidation also reaches closed panels.
  const [classification, setClassification] = useState<string>();
  const [caseCount, setCaseCount] = useState<string>();
  useInvalidation(
    [`project:${projectId}:classification:${id}`, `project:${projectId}:classification-profile`],
    () => setClassification(undefined),
    () => {},
  );
  useInvalidation(
    sourceTags(projectId),
    () => setCaseCount(undefined),
    () => {},
  );
  return (
    <article
      key={id}
      className="card"
      id={`requirement-${id}`}
      aria-labelledby={heading}
      tabIndex={-1}
      ref={articleRef}
    >
      <h3 id={heading}>{t(locale, 'requirements.detailsTitle')}</h3>
      {mentionChanged && <p role="status">{t(locale, 'glossary.mentionChanged')}</p>}
      <section aria-label={t(locale, 'summary.original')} ref={original}>
        <GlossaryOriginal {...source} version={version} highlight={highlight} collapsible={false} />
      </section>
      {!archivedAt && (
        <RequirementPassageActions
          original={original}
          text={text}
          projectId={projectId}
          requirementId={id}
          version={version}
          locale={locale}
        />
      )}
      {summaryProps && !archivedAt && (
        <RequirementSummary
          {...summaryProps}
          projectId={projectId}
          requirementId={id}
          requirementVersion={version}
          locale={locale}
        />
      )}
      <Group
        id={`${projectId}:requirement:${id}:classification`}
        title={t(locale, 'nav.classification')}
        icon="classification"
        badge={
          !archivedAt && classification ? t(locale, `classification.${classification}`) : undefined
        }
        tone={
          classification === 'confirmed'
            ? 'success'
            : classification === 'failed'
              ? 'error'
              : 'neutral'
        }
        lazy
      >
        {archivedAt ? (
          <ClassificationHistory projectId={projectId} requirementId={id} locale={locale} />
        ) : (
          <ClassificationCard {...source} version={version} onStatus={setClassification} />
        )}
      </Group>
      <Group
        id={`${projectId}:requirement:${id}:revisions`}
        title={t(locale, 'requirements.history')}
        icon="history"
        badge={version}
        defaultOpen={false}
        lazy
      >
        <RequirementRevisionHistory
          projectId={projectId}
          requirementId={id}
          version={version}
          locale={locale}
        />
      </Group>
      {!archivedAt &&
        summary?.status === 'ready' &&
        summary.version === version &&
        summary.text && <RequirementSummaryProvenance summary={summary} locale={locale} />}
      <Group
        id={`${projectId}:requirement:${id}:test-cases`}
        title={t(locale, 'nav.test-cases')}
        icon="checklist"
        badge={caseCount}
        defaultOpen={false}
        lazy
      >
        <RequirementTestCases
          onCount={setCaseCount}
          projectId={projectId}
          requirementId={id}
          locale={locale}
        />
      </Group>
      <dl>
        <div>
          <dt>{t(locale, 'requirements.metaId')}</dt>
          <dd>{row.identifier || id}</dd>
        </div>
        <div>
          <dt>{t(locale, 'requirements.metaProject')}</dt>
          <dd>{projectName}</dd>
        </div>
        <div>
          <dt>{t(locale, 'requirements.metaVersion')}</dt>
          <dd>{version}</dd>
        </div>
        <div>
          <dt>{t(locale, 'requirements.metaStatus')}</dt>
          <dd>
            {t(locale, archivedAt ? 'requirements.statusArchived' : 'requirements.statusActive')}
          </dd>
        </div>
        <div>
          <dt>{t(locale, 'requirements.metaCreatedAt')}</dt>
          <dd>
            <MetadataDate value={createdAt} locale={locale} />
          </dd>
        </div>
        <div>
          <dt>{t(locale, 'requirements.metaUpdatedAt')}</dt>
          <dd>
            <MetadataDate value={updatedAt} locale={locale} />
          </dd>
        </div>
        {archivedAt && (
          <div>
            <dt>{t(locale, 'requirements.metaArchivedAt')}</dt>
            <dd>
              <MetadataDate value={archivedAt} locale={locale} />
            </dd>
          </div>
        )}
      </dl>
      {children}
    </article>
  );
}

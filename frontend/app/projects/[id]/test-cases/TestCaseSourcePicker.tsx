'use client';
import { useCallback, useEffect, useId, useRef, useState } from 'react';
import { query } from '../../../../lib/client';
import { type Locale, t } from '../../../../lib/i18n';
import {
  type TestCaseCoverageInput,
  type TestCaseEvidenceInput,
  type TestCaseSourcePurpose,
  TestCaseSourcesDocument,
} from '../../../../lib/ui';
import { useInfinite } from '../../../../lib/useInfinite';
import { GroupSummary } from '../../../components/GroupSummary';
import { LoadMore } from '../../../components/ListControls';
import ResourceState from '../../../components/ResourceState';
import { RequirementLabel } from '../RequirementIdentifiers';
import styles from './citationHelp.module.css';
import { sourceSelection, sourceTags } from './testCaseResources';

export function TestCaseSourcePicker({
  projectId,
  locale,
  purpose,
  disabledSources,
  onClose,
  choosePassage,
  chooseCoverage,
}: {
  projectId: string;
  locale: Locale;
  purpose: TestCaseSourcePurpose;
  disabledSources: TestCaseCoverageInput[];
  onClose: () => void;
  choosePassage?: (source: TestCaseEvidenceInput) => void;
  chooseCoverage?: (source: TestCaseCoverageInput) => void;
}) {
  const load = useCallback(
    async (after: string | null) => {
      const { testCaseSources } = await query(
        TestCaseSourcesDocument,
        { projectId, purpose, first: 20, after },
        { cache: false },
      );
      return {
        edges: testCaseSources.items.map((item) => ({
          node: { ...item, id: item.requirementId },
          cursor: item.requirementId,
        })),
        pageInfo: testCaseSources.pageInfo,
      };
    },
    [projectId, purpose],
  );
  const list = useInfinite({
    identity: JSON.stringify(['test-case-sources', projectId, purpose]),
    tags: sourceTags(projectId),
    load,
  });
  const loadMore = useCallback(() => void list.loadMore().catch(() => {}), [list.loadMore]);
  return (
    <fieldset>
      <legend>
        {t(locale, purpose === 'COVERAGE' ? 'testCases.coverage' : 'testCases.evidence')}
      </legend>
      <button type="button" onClick={onClose}>
        {t(locale, 'requirements.cancel')}
      </button>
      {choosePassage && <p>{t(locale, 'testCases.selectionHelp')}</p>}
      <SourceHelp locale={locale} purpose={purpose} />
      <ResourceState
        locale={locale}
        loading={list.loading}
        error={list.error}
        hasData={list.loaded && !list.error}
        retry={() => void list.retry().catch(() => {})}
      />
      {list.loaded && !list.error && list.rows.length === 0 && (
        <p>
          {t(locale, choosePassage ? 'testCases.noCitationSources' : 'testCases.noSources')}{' '}
          <a
            href={`/projects/${encodeURIComponent(projectId)}/requirements`}
            target="_blank"
            rel="noopener noreferrer"
          >
            {t(locale, 'testCases.openRequirements')}
          </a>
        </p>
      )}
      {!list.error &&
        list.rows.map(({ requirementId, revision }) => (
          <details className="data-group" key={`${requirementId}:${revision.version}`}>
            <GroupSummary icon="requirements">
              <RequirementLabel
                projectId={projectId}
                id={requirementId}
                format={(id) =>
                  t(locale, 'testCases.sourceLinkVersion', { id, version: revision.version })
                }
              />
            </GroupSummary>
            {choosePassage ? (
              <SourcePassage
                locale={locale}
                text={revision.text}
                select={(range) =>
                  choosePassage({ requirementId, version: revision.version, ...range })
                }
                alreadyLinked={(range) =>
                  disabledSources.some(
                    (source) =>
                      source.requirementId === requirementId &&
                      source.version === revision.version &&
                      source.start === range.start &&
                      source.end === range.end,
                  )
                }
              />
            ) : (
              <>
                <p className="user-content">{revision.text}</p>
                <button
                  type="button"
                  disabled={disabledSources.some(
                    (source) => source.requirementId === requirementId,
                  )}
                  onClick={() => chooseCoverage?.({ requirementId })}
                >
                  {t(locale, 'testCases.chooseSource')}
                </button>
              </>
            )}
          </details>
        ))}
      <LoadMore locale={locale} {...list} observe loadMore={loadMore} />
    </fieldset>
  );
}

function SourceHelp({ locale, purpose }: { locale: Locale; purpose: TestCaseSourcePurpose }) {
  const coverage = purpose === 'COVERAGE';
  const hintId = useId();
  const [open, setOpen] = useState(false);
  return (
    <div
      className={styles.help}
      onPointerEnter={(event) => {
        if (event.pointerType !== 'touch') setOpen(true);
      }}
      onPointerLeave={(event) => {
        if (!event.currentTarget.matches(':focus-within')) setOpen(false);
      }}
    >
      <button
        type="button"
        onBlur={() => setOpen(false)}
        aria-describedby={hintId}
        onClick={() => setOpen(true)}
        onFocus={() => setOpen(true)}
        onKeyDown={(event) => {
          if (event.key === 'Escape') {
            event.stopPropagation();
            setOpen(false);
          }
        }}
      >
        {t(locale, coverage ? 'testCases.coverageHelpTitle' : 'testCases.citationHelpTitle')}
      </button>
      <span role="tooltip" id={hintId} hidden={!open} className={styles.tip}>
        {t(locale, coverage ? 'testCases.coverageEligibility' : 'testCases.citationEligibility')}{' '}
        {t(locale, 'testCases.citationVersion')}
      </span>
    </div>
  );
}

type Range = { start: number; end: number };
function SourcePassage({
  locale,
  text,
  select,
  alreadyLinked,
}: {
  locale: Locale;
  text: string;
  select: (range: Range) => void;
  alreadyLinked: (range: Range) => boolean;
}) {
  const original = useRef<HTMLParagraphElement>(null);
  const [range, setRange] = useState<Range>();
  useEffect(() => {
    function update() {
      setRange(original.current ? sourceSelection(original.current, text) : undefined);
    }
    document.addEventListener('selectionchange', update);
    return () => document.removeEventListener('selectionchange', update);
  }, [text]);
  return (
    <>
      <p className="user-content" ref={original}>
        {text}
      </p>
      <button
        type="button"
        onMouseDown={(event) => event.preventDefault()}
        disabled={!range || alreadyLinked(range)}
        onClick={() => range && select(range)}
      >
        {t(locale, 'testCases.choosePassage')}
      </button>
    </>
  );
}

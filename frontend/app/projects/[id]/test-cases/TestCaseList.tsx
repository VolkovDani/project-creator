'use client';
import Link from 'next/link';
import { useEffect } from 'react';
import type { TestCaseCoverageInput } from '../../../../lib/generated';
import { type Locale, t } from '../../../../lib/i18n';
import type { InfiniteSnapshot } from '../../../../lib/infinite';
import { DesignIcon } from '../../../components/DesignIcon';
import { LoadMore } from '../../../components/ListControls';
import ResourceState from '../../../components/ResourceState';
import { caseHref, useCaseList } from './testCaseResources';
import styles from './testCases.module.css';

export function caseCount(
  list: Pick<InfiniteSnapshot<unknown>, 'rows' | 'loaded' | 'loading' | 'error' | 'hasNextPage'>,
) {
  if (!list.loaded || list.loading || list.error) return undefined;
  return `${list.rows.length}${list.hasNextPage ? '+' : ''}`;
}

export function TestCaseList({
  projectId,
  locale,
  requirementId,
  attach,
  onCount,
}: {
  projectId: string;
  locale: Locale;
  requirementId?: string;
  attach?: TestCaseCoverageInput;
  onCount?: (count: string | undefined) => void;
}) {
  const list = useCaseList(projectId, requirementId);
  const { rows, loaded, loading, error, hasNextPage } = list;
  useEffect(() => {
    onCount?.(caseCount({ rows, loaded, loading, error, hasNextPage }));
  }, [onCount, rows, loaded, loading, error, hasNextPage]);
  return (
    <>
      <ResourceState
        locale={locale}
        loading={loading}
        error={error}
        hasData={loaded && !error}
        retry={() => void list.retry().catch(() => {})}
      />
      {loaded && !error && rows.length === 0 && <p>{t(locale, 'testCases.empty')}</p>}
      {!error && rows.length > 0 && (
        <ul className={styles.cases}>
          {rows.map(({ id, title }) => (
            <li key={id}>
              <Link
                href={caseHref(projectId, {
                  id,
                  coverage: attach,
                  mode: attach ? 'attach' : undefined,
                })}
              >
                <DesignIcon name="test-cases" />
                <span>{title}</span>
                <DesignIcon name="next" />
              </Link>
            </li>
          ))}
        </ul>
      )}
      <LoadMore locale={locale} {...list} observe />
    </>
  );
}

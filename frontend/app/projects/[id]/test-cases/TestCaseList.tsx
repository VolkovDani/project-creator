'use client';
import Link from 'next/link';
import type { TestCaseCoverageInput } from '../../../../lib/generated';
import { type Locale, t } from '../../../../lib/i18n';
import { DesignIcon } from '../../../components/DesignIcon';
import { LoadMore } from '../../../components/ListControls';
import ResourceState from '../../../components/ResourceState';
import { caseHref, useCaseList } from './testCaseResources';
import styles from './testCases.module.css';

export function TestCaseList({
  projectId,
  locale,
  requirementId,
  attach,
}: {
  projectId: string;
  locale: Locale;
  requirementId?: string;
  attach?: TestCaseCoverageInput;
}) {
  const list = useCaseList(projectId, requirementId);
  return (
    <>
      <ResourceState
        locale={locale}
        loading={list.loading}
        error={list.error}
        hasData={list.loaded && !list.error}
        retry={() => void list.retry().catch(() => {})}
      />
      {list.loaded && !list.error && list.rows.length === 0 && (
        <p>{t(locale, 'testCases.empty')}</p>
      )}
      {!list.error && list.rows.length > 0 && (
        <ul className={styles.cases}>
          {list.rows.map(({ id, title }) => (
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

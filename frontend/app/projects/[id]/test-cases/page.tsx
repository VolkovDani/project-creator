'use client';
import Link from 'next/link';
import { useSearchParams } from 'next/navigation';
import { useCallback } from 'react';
import { query } from '../../../../lib/client';
import { type Locale, t } from '../../../../lib/i18n';
import { ProjectTestCaseDocument, type TestCaseCoverageInput } from '../../../../lib/ui';
import { useResource } from '../../../../lib/useResource';
import { useCapabilities } from '../../../components/Access';
import ResourceState from '../../../components/ResourceState';
import { ButtonLink } from '../../../components/ui';
import { useProject } from '../ProjectShell';
import { TestCaseDetails } from './TestCaseDetails';
import { TestCaseEditor } from './TestCaseEditor';
import { TestCaseList } from './TestCaseList';
import { caseHref, coverageFromParams, sourceTags } from './testCaseResources';

export default function TestCasesPage() {
  const { project, locale } = useProject();
  const params = useSearchParams();
  const id = params.get('case');
  const { canEdit } = useCapabilities();
  const mode = canEdit ? params.get('mode') : null;
  const coverage = coverageFromParams(params);
  const editing = mode === 'edit' || mode === 'create';
  const attach = mode === 'attach' ? coverage : undefined;
  const list = !id && !editing;
  return (
    <section aria-labelledby="test-cases-heading">
      <h2 id="test-cases-heading">{t(locale, 'nav.test-cases')}</h2>
      {list ? (
        <>
          {attach ? (
            <p>{t(locale, 'testCases.chooseCase')}</p>
          ) : (
            <>
              <p>{t(locale, 'ui.test-casesHelp')}</p>
              {canEdit && (
                <p>
                  <ButtonLink href={caseHref(project.id, { mode: 'create' })}>
                    {t(locale, 'testCases.create')}
                  </ButtonLink>
                </p>
              )}
            </>
          )}
          <TestCaseList projectId={project.id} locale={locale} attach={attach} />
        </>
      ) : (
        <>
          <p>
            <Link href={caseHref(project.id)}>{t(locale, 'testCases.list')}</Link>
          </p>
          {id ? (
            <ExistingCase
              key={JSON.stringify([id, mode, attach])}
              id={id}
              editing={editing}
              projectId={project.id}
              locale={locale}
              attach={attach}
            />
          ) : (
            <TestCaseEditor
              key={JSON.stringify(coverage)}
              locale={locale}
              projectId={project.id}
              coverage={coverage}
            />
          )}
        </>
      )}
    </section>
  );
}

function ExistingCase({
  id,
  editing,
  projectId,
  locale,
  attach,
}: {
  id: string;
  editing: boolean;
  projectId: string;
  locale: Locale;
  attach?: TestCaseCoverageInput;
}) {
  const load = useCallback(
    () => query(ProjectTestCaseDocument, { projectId, id }, { tags: sourceTags(projectId) }),
    [projectId, id],
  );
  const { data, loading, error, reload } = useResource(load, sourceTags(projectId));
  const model = error ? undefined : data?.testCase;
  return (
    <>
      <ResourceState
        locale={locale}
        loading={loading}
        error={error}
        hasData={model != null}
        retry={() => void reload()}
      />
      {model ? (
        editing ? (
          <TestCaseEditor locale={locale} projectId={projectId} model={model} />
        ) : (
          <TestCaseDetails locale={locale} model={model} attach={attach} />
        )
      ) : (
        !loading && !error && <p>{t(locale, 'testCases.notFound')}</p>
      )}
    </>
  );
}

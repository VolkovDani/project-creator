'use client';
import { usePathname } from 'next/navigation';
import { createContext, useCallback, useContext } from 'react';
import { type Locale, t } from '../../../lib/i18n';
import type { ProjectDetailQuery } from '../../../lib/ui';
import { loadProjectDetail } from '../../../lib/useProjects';
import { type Initial, useResource } from '../../../lib/useResource';
import { AccessContext } from '../../components/Access';
import { useLocale } from '../../components/LocaleProvider';
import ResourceState from '../../components/ResourceState';
import { GlossaryActions } from './GlossaryActions';
import { ProjectNavigation } from './ProjectNavigation';
import styles from './ProjectShell.module.css';
import { RequirementIdentifiers } from './RequirementIdentifiers';

type Project = NonNullable<ProjectDetailQuery['project']>;
const Context = createContext<{
  project: Project;
  analysisDefaultThreshold: number;
  locale: Locale;
} | null>(null);
export function useProject() {
  const context = useContext(Context);
  if (!context) throw Error('Project context unavailable');
  return context;
}
export default function ProjectShell({
  id,
  children,
  initial,
}: {
  id: string;
  children: React.ReactNode;
  initial: Initial<ProjectDetailQuery>;
}) {
  const { locale } = useLocale();
  const pathname = usePathname();
  const loader = useCallback(() => loadProjectDetail(id), [id]);
  const { data, loading, error, reload } = useResource(
    loader,
    [`project:${id}`, 'access'],
    initial,
  );
  const project = error ? null : data?.project;
  const base = `/projects/${encodeURIComponent(id)}`;
  return (
    <AccessContext.Provider
      value={data ? { access: data.currentAccess, project: project ?? undefined } : null}
    >
      <ProjectNavigation name={project?.name} locale={locale} base={base} pathname={pathname}>
        <header className={styles.header}>
          <h1 tabIndex={-1}>{project?.name || t(locale, 'ui.project')}</h1>
          {project?.archived && <p>{t(locale, 'access.archived')}</p>}
        </header>
        <ResourceState
          locale={locale}
          loading={loading}
          error={error}
          hasData={data !== undefined}
          retry={() => void reload()}
        />
        {project && data ? (
          <Context.Provider
            value={{ project, locale, analysisDefaultThreshold: data.analysisDefaultThreshold }}
          >
            <RequirementIdentifiers projectId={id}>
              {['requirements', 'indexing', 'analysis', 'technical/analysis-history'].some(
                (section) => pathname === `${base}/${section}`,
              ) ? (
                <GlossaryActions key={pathname} projectId={id} locale={locale}>
                  {children}
                </GlossaryActions>
              ) : (
                children
              )}
            </RequirementIdentifiers>
          </Context.Provider>
        ) : (
          !loading && (
            <p>
              {t(
                locale,
                data?.currentAccess.gateway || error ? 'access.unavailable' : 'app.notFound',
              )}
            </p>
          )
        )}
      </ProjectNavigation>
    </AccessContext.Provider>
  );
}

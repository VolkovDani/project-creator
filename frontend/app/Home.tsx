'use client';
import Link from 'next/link';
import { useCallback, useContext, useState } from 'react';
import type { Access } from '../lib/access';
import type { ProjectConnectionQuery } from '../lib/generated';
import { t } from '../lib/i18n';
import { InitialCursor } from '../lib/live';
import { type ProjectPage, useProjects } from '../lib/useProjects';
import { AccessBoundary, AccessContext, useCapabilities } from './components/Access';
import { DesignIcon } from './components/DesignIcon';
import LegacyProjectWarning from './components/LegacyProjectWarning';
import { LoadMore } from './components/ListControls';
import { useLocale } from './components/LocaleProvider';
import PageMetadata from './components/PageMetadata';
import ResourceState from './components/ResourceState';
import { NoAccess, Role, UserMenu } from './components/UserMenu';
import { ButtonLink, Card, SegmentedButtons } from './components/ui';
import { VirtualList } from './components/VirtualList';
import styles from './Projects.module.css';
export default function Home({
  initial,
  access,
  cursor,
}: {
  initial: ProjectPage | null;
  access?: Access;
  cursor?: string;
}) {
  return (
    <InitialCursor.Provider value={cursor}>
      <AccessBoundary initial={access}>
        <Projects initial={initial} />
      </AccessBoundary>
    </InitialCursor.Provider>
  );
}
function Projects({ initial }: { initial: ProjectPage | null }) {
  const { locale } = useLocale();
  const { canCreateProjects, systemAdmin, gateway } = useCapabilities();
  const [view, setView] = useState<'active' | 'archive'>('active');
  return (
    <main className={styles.page}>
      <PageMetadata titleKey="app.title" />
      <div className="top">
        <h1>{t(locale, 'app.title')}</h1>
        <UserMenu />
      </div>
      {gateway && systemAdmin && <LegacyProjectWarning locale={locale} />}
      <div className={styles.toolbar}>
        <SegmentedButtons
          label={t(locale, 'app.title')}
          value={view}
          options={[
            { value: 'active', label: t(locale, 'access.active') },
            { value: 'archive', label: t(locale, 'access.archive') },
          ]}
          onChange={setView}
        />
        {canCreateProjects && (
          <ButtonLink href="/projects/new">
            <span className={styles.add} aria-hidden="true">
              +
            </span>
            {t(locale, 'app.create')}
          </ButtonLink>
        )}
      </div>
      <ProjectList
        key={view}
        archived={view === 'archive'}
        initial={view === 'active' ? initial : undefined}
      />
    </main>
  );
}
function ProjectCard({
  project,
}: {
  project: ProjectConnectionQuery['projectsConnection']['edges'][number]['node'];
}) {
  const { locale } = useLocale();
  const { gateway, systemAdmin } = useCapabilities();
  return (
    <Card className={styles.project}>
      <h2>
        <Link className={styles.projectLink} href={`/projects/${encodeURIComponent(project.id)}`}>
          <DesignIcon name="projects" className={styles.folder} />
          <span>{project.name}</span>
          <DesignIcon name="next" />
        </Link>
      </h2>
      {gateway && <Role role={project.role} systemAdmin={systemAdmin} locale={locale} />}
      <p>{project.goal}</p>
    </Card>
  );
}
function ProjectList({ initial, archived }: { initial?: ProjectPage | null; archived: boolean }) {
  const scope = useContext(AccessContext);
  const { gateway } = useCapabilities();
  const { locale } = useLocale();
  const list = useProjects(initial, archived);
  const more = useCallback(() => {
    if (!list.loading && !list.error && list.hasNextPage) void list.loadMore().catch(() => {});
  }, [list.loading, list.error, list.hasNextPage, list.loadMore]);
  return (
    <section className={styles.list} aria-label={t(locale, 'app.title')} aria-busy={list.loading}>
      <div className={list.loaded ? styles.summary : undefined}>
        {list.loaded && (
          <p className={styles.total}>{t(locale, 'list.total', { total: list.totalCount })}</p>
        )}
        <ResourceState
          locale={locale}
          loading={list.loading}
          error={list.error}
          hasData={list.loaded}
          retry={() => void list.retry().catch(() => {})}
        />
      </div>
      {list.loaded &&
        list.rows.length === 0 &&
        (archived ? (
          <p>{t(locale, 'access.emptyArchive')}</p>
        ) : scope && gateway ? (
          <NoAccess locale={locale} login={scope.access.login} />
        ) : (
          <p>{t(locale, 'app.empty')}</p>
        ))}
      <VirtualList
        identity={archived ? 'projects:archive' : 'projects'}
        items={list.rows}
        keyOf={(row) => row.id}
        renderItem={(project) => <ProjectCard project={project} />}
        onEndReached={more}
      />
      <LoadMore locale={locale} {...list} loadMore={more} />
    </section>
  );
}

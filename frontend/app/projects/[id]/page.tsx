'use client';
import Link from 'next/link';
import { t } from '../../../lib/i18n';
import { DesignIcon } from '../../components/DesignIcon';
import { Card } from '../../components/ui';
import { ProjectActions } from './ProjectActions';
import { sectionLabel, sections } from './ProjectNavigation';
import { useProject } from './ProjectShell';
import styles from './ProjectShell.module.css';

const destinations = sections.filter((key) => key !== 'overview');

export default function ProjectPage() {
  const { project, locale } = useProject();
  return (
    <>
      <Card as="section" className={styles.overview}>
        <h2>{t(locale, 'nav.overview')}</h2>
        <h3>{t(locale, 'app.goal')}</h3>
        <p className="user-content">{project.goal}</p>
        <h3>{t(locale, 'app.description')}</h3>
        <p className="user-content">{project.description}</p>
        <ProjectActions project={project} locale={locale} />
      </Card>
      <section className={styles.sections} aria-labelledby="project-sections">
        <div className={styles.sectionsTitle}>
          <h2 id="project-sections">{t(locale, 'ui.sections')}</h2>
          <p>{t(locale, 'list.total', { total: destinations.length })}</p>
        </div>
        <div className="overview-links">
          {destinations.map((key) => (
            <Link
              className="card"
              key={key}
              href={`/projects/${encodeURIComponent(project.id)}/${key}`}
            >
              <div className={styles.destination}>
                <DesignIcon name={key} />
                <strong>{sectionLabel(locale, key)}</strong>
                <DesignIcon name="next" />
              </div>
              <p>{t(locale, `ui.${key}Help`)}</p>
            </Link>
          ))}
        </div>
      </section>
    </>
  );
}

'use client';
import { t } from '../../../../lib/i18n';
import { useCapabilities } from '../../../components/Access';
import { GroupSummary } from '../../../components/GroupSummary';
import { useProject } from '../ProjectShell';
import Requirements from '../Requirements';
import type { InitialRequirements } from './connection';
import styles from './requirements.module.css';
export default function RequirementsView({ initial }: { initial?: InitialRequirements }) {
  const { canEdit } = useCapabilities();
  const { project, locale } = useProject();
  return (
    <div className={styles.layout}>
      <nav className={styles.contents} aria-label={t(locale, 'ui.onThisPage')}>
        <details className="data-group" open>
          <GroupSummary icon="summary">{t(locale, 'ui.onThisPage')}</GroupSummary>
          <a href="#requirement-search">{t(locale, 'rag.requirementsSearchTitle')}</a>
          {canEdit && <a href="#requirement-entry">{t(locale, 'requirements.add')}</a>}
          <a href="#requirements-list">{t(locale, 'ui.requirementsGroup')}</a>
          <a href="#requirements-archive">{t(locale, 'requirements.archiveTitle')}</a>
        </details>
      </nav>

      <Requirements
        key={project.id}
        projectId={project.id}
        projectName={project.name}
        locale={locale}
        initial={initial}
      />
    </div>
  );
}

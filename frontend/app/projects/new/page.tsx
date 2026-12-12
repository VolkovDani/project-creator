'use client';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { t } from '../../../lib/i18n';
import { AccessBoundary, useCapabilities } from '../../components/Access';
import { useLocale } from '../../components/LocaleProvider';
import PageMetadata from '../../components/PageMetadata';
import { UserMenu } from '../../components/UserMenu';
import { Card } from '../../components/ui';
import styles from '../../Projects.module.css';
import ProjectForm from '../ProjectForm';

export default function NewProject() {
  return (
    <main className={styles.page}>
      <PageMetadata titleKey="app.create" />
      <AccessBoundary>
        <CreateProject />
      </AccessBoundary>
    </main>
  );
}
function CreateProject() {
  const { locale } = useLocale();
  const { canCreateProjects } = useCapabilities();
  const router = useRouter();
  return (
    <>
      <div className="top">
        <Link href="/">{t(locale, 'app.back')}</Link>
        <UserMenu />
      </div>
      {canCreateProjects ? (
        <Card as="section" className={styles.create}>
          <h1>{t(locale, 'app.create')}</h1>
          <ProjectForm onSaved={(id) => router.push(`/projects/${encodeURIComponent(id)}`)} />
        </Card>
      ) : (
        <p>{t(locale, 'access.forbidden')}</p>
      )}
    </>
  );
}

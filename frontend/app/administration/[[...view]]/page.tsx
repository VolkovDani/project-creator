'use client';
import Link from 'next/link';
import { t } from '../../../lib/i18n';
import { AccessBoundary } from '../../components/Access';
import { useLocale } from '../../components/LocaleProvider';
import PageMetadata from '../../components/PageMetadata';
import { UserMenu } from '../../components/UserMenu';
import Administration from '../Administration';

export default function AdministrationPage() {
  const { locale } = useLocale();
  return (
    <main>
      <PageMetadata titleKey="access.administration" />
      <AccessBoundary>
        <div className="top">
          <Link href="/">{t(locale, 'app.back')}</Link>
          <UserMenu />
        </div>
        <h1>{t(locale, 'access.administration')}</h1>
        <Administration />
      </AccessBoundary>
    </main>
  );
}

'use client';
import Link from 'next/link';
import { query } from '../../lib/client';
import { type Locale, t } from '../../lib/i18n';
import { AccessMatrixDocument } from '../../lib/ui';
import { useResource } from '../../lib/useResource';

const tags = ['access', 'projects'];
async function loadCount() {
  const { accessMatrix } = await query(AccessMatrixDocument, { withoutAdmins: true }, { tags });
  return accessMatrix.projects.length;
}
export default function LegacyProjectWarning({ locale }: { locale: Locale }) {
  const { data: count, error } = useResource(loadCount, tags);
  if (!count || error) return null;
  return (
    <p role="status">
      {t(locale, 'access.missing', { count })}{' '}
      <Link href="/administration/matrix">{t(locale, 'access.openMatrix')}</Link>
    </p>
  );
}

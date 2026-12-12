'use client';
import Link from 'next/link';
import { useCallback } from 'react';
import { query } from '../../lib/client';
import { type Locale, t } from '../../lib/i18n';
import { AccessAuditDocument } from '../../lib/ui';
import { useInfinite } from '../../lib/useInfinite';
import { LoadMore } from '../components/ListControls';
import ResourceState from '../components/ResourceState';
import styles from './Administration.module.css';

export function auditValue(locale: Locale, action: string, raw: string) {
  if (action === 'creation') return t(locale, raw === 'true' ? 'access.allowed' : 'access.denied');
  if (action === 'archive' || action === 'restore')
    return t(locale, raw === 'true' ? 'access.archive' : 'access.active');
  return t(locale, `access.${raw || 'none'}`);
}
const tags = ['access', 'directory', 'projects'];
export default function AccessAudit({ projectId, locale }: { projectId?: string; locale: Locale }) {
  const load = useCallback(
    async (after: string | null) => {
      const { accessAudit } = await query(
        AccessAuditDocument,
        { projectId, after, first: 40 },
        { tags },
      );
      return {
        edges: accessAudit.items.map((node) => ({ cursor: node.id, node })),
        pageInfo: accessAudit.pageInfo,
      };
    },
    [projectId],
  );
  const list = useInfinite({ identity: `access-audit:${JSON.stringify(projectId)}`, tags, load });
  return (
    <>
      <ResourceState
        locale={locale}
        loading={list.loading}
        error={list.error}
        hasData={list.loaded}
        retry={() => void list.retry().catch(() => {})}
      />
      {list.loaded && !list.rows.length && <p>{t(locale, 'access.noMatches')}</p>}
      {!!list.rows.length && !list.error && (
        <div className={styles.scroll}>
          <table>
            <thead>
              <tr>
                <th>{t(locale, 'access.date')}</th>
                <th>{t(locale, 'access.actor')}</th>
                {!projectId && <th>{t(locale, 'ui.project')}</th>}
                <th>{t(locale, 'access.login')}</th>
                <th>{t(locale, 'access.event')}</th>
                <th>{t(locale, 'access.change')}</th>
              </tr>
            </thead>
            <tbody>
              {list.rows.map((item) => (
                <tr key={item.id}>
                  <td>
                    <time dateTime={item.createdAt}>
                      {new Date(item.createdAt).toLocaleString(locale)}
                    </time>
                  </td>
                  <td>{item.actor === '[local]' ? t(locale, 'access.local') : item.actor}</td>
                  {!projectId && (
                    <td>
                      {item.projectId && (
                        <Link href={`/projects/${encodeURIComponent(item.projectId)}`}>
                          {item.projectName || item.projectId}
                        </Link>
                      )}
                    </td>
                  )}
                  <td>{item.login}</td>
                  <td>{t(locale, `access.audit.${item.action}`)}</td>
                  <td>
                    {item.action !== 'register' && (
                      <>
                        {auditValue(locale, item.action, item.previousValue)} →{' '}
                        {auditValue(locale, item.action, item.newValue)}
                      </>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          <LoadMore
            locale={locale}
            {...list}
            observe
            loadMore={() => void list.loadMore().catch(() => {})}
          />
        </div>
      )}
    </>
  );
}

'use client';
import { createContext, type ReactNode, useContext } from 'react';
import { type Access, capabilities, type ProjectScope } from '../../lib/access';
import { query } from '../../lib/client';
import { CurrentAccessDocument } from '../../lib/ui';
import { useResource } from '../../lib/useResource';
import { useLocale } from './LocaleProvider';
import ResourceState from './ResourceState';

type Scope = { access: Access; project?: ProjectScope };
export const AccessContext = createContext<Scope | null>(null);
export function useCapabilities() {
  const scope = useContext(AccessContext);
  // Standalone components retain the local, single-user behaviour.
  return capabilities(
    scope?.access ?? {
      gateway: false,
      login: '',
      systemAdmin: false,
      canCreateProjects: true,
      revision: '',
    },
    scope?.project,
  );
}
async function currentAccess() {
  return (await query(CurrentAccessDocument, {}, { tags: ['access'] })).currentAccess;
}
export function AccessBoundary({ initial, children }: { initial?: Access; children: ReactNode }) {
  const { locale } = useLocale();
  const { data, loading, error, reload } = useResource(
    currentAccess,
    ['access'],
    initial ? { data: initial } : undefined,
  );
  if (!data || error)
    return (
      <ResourceState
        locale={locale}
        loading={loading}
        error={error}
        hasData={false}
        retry={() => void reload()}
      />
    );
  return <AccessContext.Provider value={{ access: data }}>{children}</AccessContext.Provider>;
}

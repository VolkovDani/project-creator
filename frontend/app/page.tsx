import { ProjectConnectionDocument } from '../lib/generated';
import { snapshot } from '../lib/server';
import Home from './Home';

export const dynamic = 'force-dynamic';

export default async function Page() {
  const result = await snapshot(ProjectConnectionDocument, { first: 40, after: null }).catch(
    () => null,
  );
  return (
    <Home
      access={result?.data.currentAccess}
      initial={result?.data.projectsConnection ?? null}
      cursor={result?.cursor}
    />
  );
}

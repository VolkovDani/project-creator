import { projectSnapshot } from '../../../lib/server';
import ProjectLayout from './ProjectLayout';

export const dynamic = 'force-dynamic';

export default async function Layout({
  children,
  params,
}: {
  children: React.ReactNode;
  params: Promise<{ id: string }>;
}) {
  const { id } = await params;
  const result = await projectSnapshot(id);
  return (
    <ProjectLayout
      id={id}
      initial={result ? { data: result.data } : { error: true }}
      cursor={result?.cursor}
    >
      {children}
    </ProjectLayout>
  );
}

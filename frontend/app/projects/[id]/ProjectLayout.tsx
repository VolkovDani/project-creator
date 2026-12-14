'use client';
import { useSelectedLayoutSegments } from 'next/navigation';
import type { ProjectDetailQuery } from '../../../lib/generated';
import { InitialCursor } from '../../../lib/live';
import type { Initial } from '../../../lib/useResource';
import PageMetadata from '../../components/PageMetadata';
import ProjectShell from './ProjectShell';
export default function ProjectLayout({
  children,
  id,
  initial,
  cursor,
}: {
  children: React.ReactNode;
  id: string;
  initial: Initial<ProjectDetailQuery>;
  cursor?: string;
}) {
  const [section = 'overview', child] = useSelectedLayoutSegments();

  const pages: Record<string, [string, string]> = {
    'technical/administration': ['access.administration', 'access.adminHelp'],
    'technical/analysis-history': ['analysis.history', 'analysis.historyHelp'],
    'analysis/external-proposals': ['externalProposals.title', 'externalProposals.help'],
    'analysis/gitlab': ['gitlab.title', 'gitlab.help'],
    'test-cases/impact': ['caseImpact.title', 'caseImpact.help'],
  };
  const [titleKey, descriptionKey] = pages[`${section}/${child}`] ?? [
    `nav.${section}`,
    section === 'overview' ? undefined : `ui.${section}Help`,
  ];
  return (
    <>
      <PageMetadata titleKey={titleKey} descriptionKey={descriptionKey} />

      <InitialCursor.Provider value={cursor}>
        <ProjectShell key={id} id={id} initial={initial}>
          {children}
        </ProjectShell>
      </InitialCursor.Provider>
    </>
  );
}

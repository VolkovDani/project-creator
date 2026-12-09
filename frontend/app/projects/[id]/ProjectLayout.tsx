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
  const history = section === 'technical' && child === 'analysis-history';
  const externalProposals = section === 'analysis' && child === 'external-proposals';
  const impact = section === 'test-cases' && child === 'impact';
  const titleKey = history
    ? 'analysis.history'
    : externalProposals
      ? 'externalProposals.title'
      : impact
        ? 'caseImpact.title'
        : `nav.${section}`;
  const descriptionKey = history
    ? 'analysis.historyHelp'
    : externalProposals
      ? 'externalProposals.help'
      : impact
        ? 'caseImpact.help'
        : section === 'overview'
          ? undefined
          : `ui.${section}Help`;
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

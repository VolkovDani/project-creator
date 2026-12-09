import { query } from './client';
import { ProjectConnectionDocument, type ProjectConnectionQuery } from './ui';
import { useInfinite } from './useInfinite';

async function loadProjects(after: string | null) {
  return (await query(ProjectConnectionDocument, { first: 40, after })).projectsConnection;
}

export type ProjectPage = ProjectConnectionQuery['projectsConnection'];
export function useProjects(initial?: ProjectPage | null) {
  return useInfinite({ identity: 'projects', initial, tags: ['projects'], load: loadProjects });
}

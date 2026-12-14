import { useCallback } from 'react';
import { query } from './client';
import {
  ProjectConnectionDocument,
  type ProjectConnectionQuery,
  ProjectDetailDocument,
} from './ui';
import { useInfinite } from './useInfinite';

export type ProjectPage = ProjectConnectionQuery['projectsConnection'];
const listTags = ['projects', 'access'];
export function loadProjectDetail(id: string) {
  return query(ProjectDetailDocument, { id }, { tags: [`project:${id}`, 'access'] });
}
export async function loadProjectList(after: string | null, archived: boolean) {
  return (
    await query(ProjectConnectionDocument, { first: 40, after, archived }, { tags: listTags })
  ).projectsConnection;
}
export function useProjects(initial?: ProjectPage | null, archived = false) {
  const load = useCallback((after: string | null) => loadProjectList(after, archived), [archived]);
  return useInfinite({
    identity: archived ? 'projects:archive' : 'projects',
    initial,
    tags: listTags,
    load,
  });
}

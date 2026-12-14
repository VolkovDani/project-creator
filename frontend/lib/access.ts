import type { CurrentAccessQuery, ProjectDetailQuery, ProjectRoleChangeInput } from './generated';

export type Access = CurrentAccessQuery['currentAccess'];
export type ProjectScope = Pick<
  NonNullable<ProjectDetailQuery['project']>,
  'id' | 'name' | 'role' | 'archived'
>;
export function capabilities(access: Access, project?: ProjectScope) {
  const { gateway, systemAdmin } = access;
  const unrestricted = !gateway || systemAdmin;
  const canManage = unrestricted || project?.role === 'admin';
  const writable = !project?.archived;
  return {
    gateway,
    systemAdmin,
    canManage,
    canCreateProjects: unrestricted || access.canCreateProjects,
    canEdit: writable && (canManage || project?.role === 'editor'),
    canIndex: writable && canManage,
    canSetLimits: writable && unrestricted,
  };
}

export const roles = ['', 'viewer', 'editor', 'admin'];
export type Change = ProjectRoleChangeInput & { selected: boolean };
export function reviseChange(change: ProjectRoleChangeInput, role: string): Change {
  return { ...change, role, selected: roles.indexOf(role) > roles.indexOf(change.previousRole) };
}
export function previewChanges(changes: ProjectRoleChangeInput[]) {
  return changes.map((row) => reviseChange(row, row.role));
}
export function selectedChanges(rows: Change[]): ProjectRoleChangeInput[] {
  return rows
    .filter((row) => row.selected && row.role !== row.previousRole)
    .map(({ projectId, login, previousRole, role }) => ({ projectId, login, previousRole, role }));
}

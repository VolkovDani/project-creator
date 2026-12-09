import type { RequirementConnectionQuery } from '../../../../lib/generated';

export type InitialRequirements = RequirementConnectionQuery['requirementsConnection'] | null;

export function requirementPage(projectId: string, after: string | null) {
  return { projectId, first: 40, after };
}

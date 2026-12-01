export function impactHref(projectId: string, requirementId: string, reportId?: string) {
  const search = new URLSearchParams({ requirement: requirementId });
  if (reportId) search.set('report', reportId);
  return `/projects/${encodeURIComponent(projectId)}/test-cases/impact?${search}`;
}

export function caseFieldAnchor(fieldId: string) {
  return `test-case-field-${fieldId}`;
}

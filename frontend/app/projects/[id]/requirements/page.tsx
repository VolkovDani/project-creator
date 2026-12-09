import { RequirementConnectionDocument } from '../../../../lib/generated';
import { projectSnapshot, snapshot } from '../../../../lib/server';
import { requirementPage } from './connection';
import RequirementsView from './RequirementsView';

export default async function RequirementsPage({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  const project = await projectSnapshot(id);
  // The layout owns the access error. A successful local retry mounts the
  // requirements list for the first time, with no failed list request to retry.
  if (!project?.data.project) return <RequirementsView />;
  const initial = await snapshot(RequirementConnectionDocument, requirementPage(id, null))
    .then(({ data }) => data.requirementsConnection)
    .catch(() => null);
  return <RequirementsView initial={initial} />;
}

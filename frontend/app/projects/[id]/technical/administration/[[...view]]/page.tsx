'use client';
import Administration from '../../../../../administration/Administration';
import { useProject } from '../../../ProjectShell';
export default function ProjectAdministrationPage() {
  const { project } = useProject();
  return <Administration projectId={project.id} />;
}

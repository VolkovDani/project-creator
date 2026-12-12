'use client';
import { useState } from 'react';
import { query } from '../../../lib/client';
import { type Locale, t } from '../../../lib/i18n';
import {
  ArchiveProjectDocument,
  ProjectArchivePreviewDocument,
  type ProjectArchivePreviewQuery,
  type ProjectDetailQuery,
  RestoreProjectDocument,
} from '../../../lib/ui';
import { useCapabilities } from '../../components/Access';
import ConfirmationDialog from '../../components/ConfirmationDialog';
import ProjectForm from '../ProjectForm';

type Preview = ProjectArchivePreviewQuery['projectArchivePreview'];
type Project = NonNullable<ProjectDetailQuery['project']>;
export function ArchiveNotice({
  name,
  locale,
  preview,
}: {
  name: string;
  locale: Locale;
  preview: Preview;
}) {
  const { archived, pending, active } = preview;
  return (
    <>
      <p>{t(locale, archived ? 'access.restoreHelp' : 'access.archiveHelp', { name })}</p>
      <p>{t(locale, 'access.counts', { pending, active })}</p>
    </>
  );
}
export function ProjectActions({ project, locale }: { project: Project; locale: Locale }) {
  const { canManage } = useCapabilities();
  const [editing, setEditing] = useState(false);
  const [busy, setBusy] = useState(false);
  const [preview, setPreview] = useState<Preview>();
  const [failed, setFailed] = useState(false);
  if (!canManage) return null;
  const label = t(locale, project.archived ? 'access.restoreProject' : 'access.archiveProject');
  const input = { projectId: project.id };
  async function archive(confirm: boolean) {
    if (busy) return;
    setBusy(true);
    setFailed(false);
    try {
      if (!confirm) {
        const { projectArchivePreview } = await query(ProjectArchivePreviewDocument, input, {
          cache: false,
        });
        if (projectArchivePreview.archived !== project.archived) throw Error('archive changed');
        setPreview(projectArchivePreview);
      } else {
        const options = { tags: ['projects', `project:${project.id}`, 'access'] };
        if (project.archived) await query(RestoreProjectDocument, input, options);
        else await query(ArchiveProjectDocument, input, options);
        setPreview(undefined);
      }
    } catch {
      setFailed(true);
    } finally {
      setBusy(false);
    }
  }
  const failure = failed && (
    <p className="error" role="alert">
      {t(locale, 'access.failed')}
    </p>
  );
  if (editing && !project.archived)
    return (
      <ProjectForm
        project={project}
        onSaved={() => setEditing(false)}
        onCancel={() => setEditing(false)}
      />
    );
  return (
    <>
      {!project.archived && (
        <button type="button" disabled={busy} onClick={() => setEditing(true)}>
          {t(locale, 'access.edit')}
        </button>
      )}
      <button
        type="button"
        className={project.archived ? undefined : 'destructive-action'}
        disabled={busy}
        onClick={() => void archive(false)}
      >
        {label}
      </button>
      {preview && preview.archived === project.archived ? (
        <ConfirmationDialog
          title={label}
          confirmLabel={label}
          locale={locale}
          destructive={!project.archived}
          busy={busy}
          onCancel={() => {
            setPreview(undefined);
            setFailed(false);
          }}
          onConfirm={() => void archive(true)}
        >
          <ArchiveNotice name={project.name} preview={preview} locale={locale} />
          {failure}
        </ConfirmationDialog>
      ) : (
        failure
      )}
    </>
  );
}

'use client';
import { useEffect, useRef, useState } from 'react';
import contract from '../../../contracts/project.json';
import { query } from '../../lib/client';
import { t } from '../../lib/i18n';
import { CreateProjectDocument, UpdateProjectDocument } from '../../lib/ui';
import { type FieldError, type Input, validate } from '../../lib/validation';
import { useLocale } from '../components/LocaleProvider';
import { Button, TextField } from '../components/ui';
import styles from '../Projects.module.css';

const empty: Input = { name: '', goal: '', description: '' };
const fields = ['name', 'goal', 'description'] as const;

function isFieldError(error: FieldError, field: keyof Input) {
  return error.path[0] === 'input' && error.path[1] === field;
}

export default function ProjectForm({
  project,
  onSaved,
  onCancel,
}: {
  project?: Input & { id: string };
  onSaved: (id: string) => void;
  onCancel?: () => void;
}) {
  const { locale } = useLocale();
  const [input, setInput] = useState<Input>(
    project ? { name: project.name, goal: project.goal, description: project.description } : empty,
  );
  const [errors, setErrors] = useState<FieldError[]>([]);
  const [busy, setBusy] = useState(false);
  const [submitFailure, setSubmitFailure] = useState(false);
  const active = useRef(true);
  useEffect(() => {
    active.current = true;
    return () => {
      active.current = false;
    };
  }, []);
  function update(field: keyof Input, value: string) {
    const next = { ...input, [field]: value };
    setInput(next);
    if (errors.some((error) => isFieldError(error, field))) {
      const current = validate(contract, next).errors;
      setErrors([
        ...errors.filter((error) => !isFieldError(error, field)),
        ...current.filter((error) => isFieldError(error, field)),
      ]);
    }
  }
  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setSubmitFailure(false);
    const checked = validate(contract, input);
    setErrors(checked.errors);
    if (checked.errors.length) return;
    setBusy(true);
    try {
      const result = project
        ? (
            await query(
              UpdateProjectDocument,
              { projectId: project.id, input: checked.normalized },
              { tags: ['projects', `project:${project.id}`] },
            )
          ).updateProject
        : (await query(CreateProjectDocument, { input: checked.normalized })).createProject;
      if (!active.current) return;

      if (result.fieldErrors.length) {
        setErrors(
          result.fieldErrors.map((x) => ({
            path: x.path,
            code: x.code,
            messageKey: x.messageKey,
            params: Object.fromEntries(x.params.map((p) => [p.key, p.value])),
          })),
        );
        return;
      }
      if (!result.project) throw Error('missing project');
      onSaved(result.project.id);
    } catch {
      if (active.current) setSubmitFailure(true);
    } finally {
      if (active.current) setBusy(false);
    }
  }
  return (
    <form onSubmit={submit} noValidate>
      {fields.map((field) => {
        const error = errors.find((error) => isFieldError(error, field));
        return (
          <TextField
            key={field}
            id={`project-${field}`}
            label={t(locale, `app.${field}`)}
            value={input[field]}
            required={contract.fields[field].required}
            multiline={field === 'description'}
            onChange={(value) => update(field, value)}
            error={error && t(locale, error.messageKey, error.params)}
          />
        );
      })}
      {submitFailure && (
        <p className="error" role="alert">
          {t(locale, project ? 'access.failed' : 'app.submitError')}
        </p>
      )}
      {errors.some((error) => !fields.some((field) => isFieldError(error, field))) && (
        <p className="error" role="alert">
          {t(locale, 'app.validationUnknown')}
        </p>
      )}
      <div className={styles.actions}>
        <Button type="submit" disabled={busy}>
          {t(locale, project ? 'requirements.save' : busy ? 'app.creating' : 'app.create')}
        </Button>
        {onCancel && (
          <Button variant="outlined" disabled={busy} onClick={onCancel}>
            {t(locale, 'requirements.cancel')}
          </Button>
        )}
      </div>
    </form>
  );
}

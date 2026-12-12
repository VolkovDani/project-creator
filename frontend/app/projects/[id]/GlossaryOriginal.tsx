'use client';
import { useCallback, useState } from 'react';
import { query } from '../../../lib/client';
import { type Locale, t } from '../../../lib/i18n';
import { RequirementGlossaryDocument } from '../../../lib/ui';
import { useResource } from '../../../lib/useResource';
import { GroupSummary } from '../../components/GroupSummary';
import { RequirementMarkdown } from './RequirementMarkdown';

type Props = {
  projectId: string;
  requirementId: string;
  analysisId?: string;
  version: number;
  original: string;
  highlight?: { start: number; end: number };
  locale: Locale;
};
export default function GlossaryOriginal({
  collapsible,
  ...props
}: Props & { collapsible: boolean }) {
  const [open, setOpen] = useState(false);
  if (!collapsible) return <SourceText key={props.version} {...props} />;
  return (
    <details className="data-group" onToggle={(e) => setOpen(e.currentTarget.open)}>
      <GroupSummary icon="requirements">{t(props.locale, 'summary.original')}</GroupSummary>
      {open ? <SourceText key={props.version} {...props} /> : <p>{props.original}</p>}
    </details>
  );
}
export function SourceText({
  projectId,
  requirementId,
  version,
  original,
  locale,
  analysisId,
  highlight,
}: Props) {
  const tag = `project:${projectId}:glossary`;
  const load = useCallback(
    async () =>
      (
        await query(
          RequirementGlossaryDocument,
          { projectId, requirementId, version, analysisId },
          { tags: [tag, `project:${projectId}:requirements`] },
        )
      ).requirementGlossary,
    [projectId, requirementId, version, tag, analysisId],
  );
  const result = useResource(load, [tag, `project:${projectId}:requirements`]);
  return (
    <RequirementMarkdown
      text={original}
      locale={locale}
      sourceId={requirementId}
      version={version}
      highlight={highlight}
      projectId={projectId}
      matches={result.data?.matches}
    />
  );
}

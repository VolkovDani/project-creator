import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useId, useState } from 'react';
import type { ProcessGraphMode } from '../../../../lib/generated';
import { type Locale, t } from '../../../../lib/i18n';
import { requirementURL } from '../../../../lib/rag';
import { GroupSummary } from '../../../components/GroupSummary';
import { MermaidViewer } from '../../../components/MermaidViewer';
import ResourceState from '../../../components/ResourceState';
import { useRequirementIdentifiers } from '../RequirementIdentifiers';
import { ProcessGraphDiagram } from './ProcessGraphDiagram';
import styles from './process-graphs.module.css';
import {
  processGraphMermaid,
  requirementGraphMarkdown,
  requirementGraphMermaid,
  requirementGraphPreview,
} from './processGraphMermaid';
import { type GraphDraft, type GraphNode, groupProcessGraph } from './processGraphView';

function download(text: string, filename: string, type = 'text/plain') {
  const url = URL.createObjectURL(new Blob([text], { type: `${type};charset=utf-8` }));
  const link = document.createElement('a');
  link.href = url;
  link.download = filename;
  link.click();
  window.setTimeout(() => URL.revokeObjectURL(url), 0);
}

export function ProcessGraph({
  draft,
  diagramId,
  mode,
  locale,
  projectId,
}: {
  draft: GraphDraft;
  diagramId: string;
  mode: ProcessGraphMode;
  locale: Locale;
  projectId: string;
}) {
  const lookup = useRequirementIdentifiers(projectId, [
    ...draft.nodes.flatMap((node) => (node.requirementId ? [node.requirementId] : [])),
    ...draft.edges.flatMap((edge) => edge.evidence.map((source) => source.requirementId)),
  ]);
  const { labels: identifiers, displayId } = lookup;
  const heading = useId();
  const router = useRouter();
  const [previewOpen, setPreviewOpen] = useState(false);
  const { groups, isolated } = groupProcessGraph(draft.nodes, draft.edges);
  const requirements = mode === 'REQUIREMENTS';
  const kinds = requirements ? [] : [...new Set(draft.nodes.map((node) => node.kind))];
  const title = t(locale, requirements ? 'processGraph.requirementsDraft' : 'processGraph.draft');
  const connections = t(locale, 'processGraph.connections');
  const partial = draft.partial ? t(locale, 'processGraph.partial') : undefined;
  const relation = (kind: string) => t(locale, `processGraph.edge.${kind}`);

  const preview =
    previewOpen && requirements && identifiers
      ? requirementGraphPreview(draft, projectId, identifiers)
      : null;
  const previewSource = previewOpen
    ? (preview?.source ?? processGraphMermaid(draft, projectId, '', relation))
    : '';
  const nodeActions = preview
    ? new Map(
        preview.nodes.map(({ alias, label, requirementId, version, href }) => [
          alias,
          {
            label: `${label} · ${t(locale, 'processGraph.requirement', { id: displayId(requirementId), version })}`,
            onSelect: () => router.push(href),
          },
        ]),
      )
    : undefined;

  function downloadMermaid() {
    const origin = window.location.origin;
    if (requirements) {
      download(
        requirementGraphMermaid(draft, projectId, origin, title, identifiers),
        'requirement-diagram.mmd',
      );
    } else {
      download(processGraphMermaid(draft, projectId, origin, relation), 'process-graph.mmd');
    }
  }

  function downloadMarkdown() {
    const text = requirementGraphMarkdown(
      draft,
      projectId,
      window.location.origin,
      {
        heading: title,
        connections,
        relation,
        partial,
      },
      identifiers,
    );
    download(text, 'requirement-diagram.md', 'text/markdown');
  }

  return (
    <section aria-labelledby={heading}>
      <h2 id={heading}>{title}</h2>
      <p>{t(locale, 'processGraph.sourceCount', { count: draft.sourceCount })}</p>
      {partial && <p className={styles.partial}>{partial}</p>}
      <div className={styles.downloads}>
        <button
          type="button"
          onClick={downloadMermaid}
          disabled={requirements && (lookup.loading || lookup.error)}
        >
          {t(locale, 'processGraph.downloadMermaid')}
        </button>
        {requirements && (
          <button
            type="button"
            onClick={downloadMarkdown}
            disabled={lookup.loading || lookup.error}
          >
            {t(locale, 'processGraph.downloadMarkdown')}
          </button>
        )}
      </div>
      {lookup.error && (
        <ResourceState locale={locale} loading={false} error hasData={false} retry={lookup.retry} />
      )}
      {kinds.length > 0 && (
        <ul className={styles.legend} aria-label={t(locale, 'processGraph.legend')}>
          {kinds.map((kind) => (
            <li className={styles.kind} data-kind={kind} key={kind}>
              <span className={styles.legendSwatch} aria-hidden="true" />
              {t(locale, `processGraph.node.${kind}`)}
            </li>
          ))}
        </ul>
      )}
      <ProcessGraphDiagram
        identifiers={identifiers}
        displayId={displayId}
        draft={draft}
        locale={locale}
        mode={mode}
        projectId={projectId}
      />
      <details
        className="data-group"
        onToggle={(event) => setPreviewOpen(event.currentTarget.open)}
      >
        <GroupSummary icon="process-graphs">{t(locale, 'mermaid.open')}</GroupSummary>
        {previewOpen && (!requirements || (!!identifiers && !lookup.error)) && (
          <MermaidViewer
            diagramId={diagramId}
            source={previewSource}
            locale={locale}
            nodeActions={nodeActions}
          />
        )}
      </details>
      <h3>{connections}</h3>
      <ul className={styles.graph}>
        {groups.map(({ from, branches }) => (
          <li className={styles.group} key={from.id}>
            <Node displayId={displayId} node={from} locale={locale} projectId={projectId} />
            <ul className={styles.branches}>
              {branches.map(({ edge, to }) => (
                <li
                  key={JSON.stringify([edge.to, edge.kind, edge.label])}
                  className={styles.branch}
                >
                  <div className={styles.relation}>
                    <span>{relation(edge.kind)}</span>
                    {edge.label && <strong>{edge.label}</strong>}
                  </div>
                  <Node displayId={displayId} node={to} locale={locale} projectId={projectId} />
                  <details className={`data-group ${styles.evidence}`}>
                    <GroupSummary icon="requirements" badge={edge.evidence.length}>
                      {t(locale, 'processGraph.evidence')}
                    </GroupSummary>
                    <ul>
                      {edge.evidence.map((source) => (
                        <li
                          key={JSON.stringify([
                            source.requirementId,
                            source.version,
                            source.start,
                            source.end,
                          ])}
                        >
                          <blockquote>{source.quote}</blockquote>
                          <Link
                            href={requirementURL(projectId, source.requirementId, {
                              sourceVersion: source.version,
                              start: source.start,
                              end: source.end,
                            })}
                          >
                            {t(locale, 'processGraph.requirement', {
                              id: displayId(source.requirementId),
                              version: source.version,
                            })}
                          </Link>
                        </li>
                      ))}
                    </ul>
                  </details>
                </li>
              ))}
            </ul>
          </li>
        ))}
        {isolated.map((node) => (
          <li key={node.id}>
            <Node displayId={displayId} node={node} locale={locale} projectId={projectId} />
          </li>
        ))}
      </ul>
    </section>
  );
}

function Node({
  node,
  locale,
  projectId,
  displayId,
}: {
  displayId: (id: string) => string;
  node: GraphNode;
  locale: Locale;
  projectId: string;
}) {
  const { requirementId, version } = node;
  return (
    <div className={`${styles.node} ${styles.kind}`} data-kind={node.kind}>
      {requirementId && version ? (
        <Link href={requirementURL(projectId, requirementId, { sourceVersion: version })}>
          {t(locale, 'processGraph.requirement', { id: displayId(requirementId), version })}
        </Link>
      ) : (
        <span>{t(locale, `processGraph.node.${node.kind}`)}</span>
      )}
      <strong>{node.label}</strong>
    </div>
  );
}

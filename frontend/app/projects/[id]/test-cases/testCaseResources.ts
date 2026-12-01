'use client';
import { useCallback } from 'react';
import { query } from '../../../../lib/client';
import {
  ProjectTestCasesDocument,
  type TestCaseCoverageInput,
  TestCaseSourceDocument,
  type TestCaseSourceRevisionFieldsFragment,
} from '../../../../lib/generated';
import { useInfinite } from '../../../../lib/useInfinite';
import { useResource } from '../../../../lib/useResource';

export const casesTag = (projectId: string) => `project:${projectId}:test-cases`;
export const sourceTags = (projectId: string) => [
  casesTag(projectId),
  `project:${projectId}:requirements`,
  `project:${projectId}:classifications`,
  `project:${projectId}`,
];
export const casesPath = (projectId: string) =>
  `/projects/${encodeURIComponent(projectId)}/test-cases`;

export function caseHref(
  projectId: string,
  options: { id?: string; mode?: string; coverage?: TestCaseCoverageInput } = {},
) {
  const { id, mode, coverage } = options;
  const params = new URLSearchParams();
  if (id) params.set('case', id);
  if (mode) params.set('mode', mode);
  if (coverage) {
    params.set('requirement', String(coverage.requirementId));
    if (coverage.version != null) params.set('version', String(coverage.version));
    if (coverage.start != null) params.set('start', String(coverage.start));
    if (coverage.end != null) params.set('end', String(coverage.end));
  }
  const search = params.toString();
  return `${casesPath(projectId)}${search ? `?${search}` : ''}`;
}

export function sourceHref(projectId: string, ref: TestCaseCoverageInput) {
  return caseHref(projectId, { coverage: ref }).replace('/test-cases?', '/test-cases/source?');
}

export function coverageFromParams(params: { get: (name: string) => string | null }) {
  const requirementId = params.get('requirement');
  if (!requirementId) return undefined;
  const int = (key: string) => {
    const raw = params.get(key);
    if (!raw || !/^\d+$/.test(raw)) return undefined;
    const number = Number(raw);
    return number <= 2_147_483_647 ? number : undefined;
  };
  const version = int('version');
  const start = int('start');
  const end = int('end');
  return { requirementId, version, start, end };
}

export function sourceSelection(element: HTMLElement, text: string) {
  const selection = window.getSelection();
  if (!selection || selection.isCollapsed || !selection.rangeCount || element.textContent !== text)
    return;
  const range = selection.getRangeAt(0);
  if (!element.contains(range.startContainer) || !element.contains(range.endContainer)) return;
  const prefix = range.cloneRange();
  prefix.selectNodeContents(element);
  prefix.setEnd(range.startContainer, range.startOffset);
  const start = Array.from(prefix.toString()).length;
  const selected = range.toString();
  const end = start + Array.from(selected).length;
  if (end > start && Array.from(text).slice(start, end).join('') === selected)
    return { start, end };
}

export function eligibleEvidence(
  revision: TestCaseSourceRevisionFieldsFragment | null | undefined,
) {
  return (
    !!revision?.classificationRevision &&
    (['business_requirement', 'business_rule', 'functional_requirement'].includes(
      revision.semanticType ?? '',
    ) ||
      revision.representationType === 'acceptance_criterion')
  );
}

export function useCaseList(projectId: string, requirementId?: string) {
  const load = useCallback(
    async (after: string | null) => {
      const { testCases } = await query(
        ProjectTestCasesDocument,
        { projectId, requirementId, first: 25, after },
        { cache: false },
      );
      return {
        edges: testCases.items.map((node) => ({ node, cursor: node.id })),
        pageInfo: testCases.pageInfo,
      };
    },
    [projectId, requirementId],
  );
  const list = useInfinite({
    identity: JSON.stringify(['test-cases', projectId, requirementId]),
    tags: sourceTags(projectId),
    load,
  });
  const loadMore = useCallback(() => void list.loadMore().catch(() => {}), [list.loadMore]);
  return { ...list, loadMore };
}

export function useCaseSource(projectId: string, requirementId: string, version?: number) {
  const load = useCallback(
    () =>
      query(
        TestCaseSourceDocument,
        { projectId, requirementId, version },
        { tags: sourceTags(projectId) },
      ),
    [projectId, requirementId, version],
  );
  return useResource(load, sourceTags(projectId));
}

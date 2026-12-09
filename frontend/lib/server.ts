import 'server-only';
import type { TypedDocumentNode } from '@graphql-typed-document-node/core';
import { headers } from 'next/headers';
import { cache } from 'react';
import { ProjectDetailDocument } from './generated';
import { allowSubmission } from './handler';
import { execute, failureStatus } from './upstream';

export async function runMutation<T, V>(document: TypedDocumentNode<T, V>, input: V) {
  try {
    if (!allowSubmission(await headers())) return { status: 403 };
    const { data, tags } = await execute(document, input);
    return { status: 200, data, tags };
  } catch (error) {
    return { status: failureStatus(error) };
  }
}

export async function snapshot<T, V>(document: TypedDocumentNode<T, V>, variables: V) {
  return execute(document, variables, { snapshot: true });
}

// React memoizes the layout and child page's access check for this request only.
export const projectSnapshot = cache(async (id: string) =>
  snapshot(ProjectDetailDocument, { id }).catch(() => null),
);

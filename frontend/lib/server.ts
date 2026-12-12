import 'server-only';
import type { TypedDocumentNode } from '@graphql-typed-document-node/core';
import { headers } from 'next/headers';
import { cache } from 'react';
import { CurrentAccessDocument, ProjectDetailDocument } from './generated';
import { allowSubmission } from './handler';
import { execute, failureStatus, RequestFailure } from './upstream';

export async function runMutation<T, V>(document: TypedDocumentNode<T, V>, input: V) {
  try {
    const source = await headers();
    if (!allowSubmission(source)) return { status: 403 };
    const { data, tags } = await execute(document, input, { source });
    return { status: 200, data, tags };
  } catch (error) {
    return { status: failureStatus(error) };
  }
}

export async function snapshot<T, V>(document: TypedDocumentNode<T, V>, variables: V) {
  return execute(document, variables, {
    snapshot: true,
    source: process.env.PROJECT_CREATOR_AUTH_MODE === 'gateway' ? await headers() : undefined,
  });
}

// React memoizes the layout and child page's access check for this request only.
export const projectSnapshot = cache(async (id: string) => {
  try {
    return await snapshot(ProjectDetailDocument, { id });
  } catch (error) {
    // Missing and private projects share one view. Keep the current user menu.
    if (!(error instanceof RequestFailure && error.projectDenied)) return null;
    const user = await snapshot(CurrentAccessDocument, {}).catch(() => null);
    if (!user) return null;
    return { ...user, data: { ...user.data, project: null, analysisDefaultThreshold: 0 } };
  }
});

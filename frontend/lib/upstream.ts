import type { TypedDocumentNode } from '@graphql-typed-document-node/core';
import { getVariableValues, print } from 'graphql';
import { gatewayHeaders } from './gateway';
import { inputSchema } from './registry.generated';

export class RequestFailure extends Error {
  constructor(
    readonly status: number,
    readonly projectDenied = false,
  ) {
    super('Request failed');
  }
}

export async function execute<T, V>(
  document: TypedDocumentNode<T, V>,
  input: unknown,
  options: { signal?: AbortSignal; snapshot?: boolean; source?: Pick<Headers, 'get'> } = {},
) {
  const operation = document.definitions.find((d) => d.kind === 'OperationDefinition');
  if (!operation || !input || typeof input !== 'object' || Array.isArray(input))
    throw new RequestFailure(400);
  const definitions = operation.variableDefinitions ?? [];
  if (Object.keys(input).some((key) => !definitions.some((d) => d.variable.name.value === key)))
    throw new RequestFailure(400);
  const { variableValues } = getVariableValues(
    inputSchema,
    definitions,
    input as Record<string, unknown>,
    { maxErrors: 1 },
  );
  if (!variableValues) throw new RequestFailure(400);
  const token = process.env.PROJECT_CREATOR_TOKEN;
  if (!token) throw new RequestFailure(503);
  const gateway = gatewayHeaders(options.source);
  if (!gateway) throw new RequestFailure(401);
  const body = JSON.stringify({
    query: print(document),
    operationName: operation.name?.value,
    variables: variableValues.coerced,
  });
  if (Buffer.byteLength(body) > 1048576) throw new RequestFailure(413);
  const endpoint = process.env.PROJECT_CREATOR_GRAPHQL_URL || 'http://127.0.0.1:8080/graphql';
  const timeout = AbortSignal.timeout(options.snapshot ? 15000 : 190000);
  const response = await fetch(endpoint, {
    method: 'POST',
    headers: {
      ...gateway,
      'content-type': 'application/json',
      authorization: `Bearer ${token}`,
      ...(options.snapshot ? { 'X-Project-Creator-Snapshot': '1' } : {}),
    },
    body,
    cache: 'no-store',
    redirect: 'error',
    signal: options.signal ? AbortSignal.any([options.signal, timeout]) : timeout,
  });
  if (!response.ok) {
    await response.body?.cancel();
    throw new RequestFailure(
      response.status === 401 || response.status === 403 ? response.status : 502,
      response.status === 403 &&
        response.headers.get('x-project-creator-access-denied') === 'project',
    );
  }
  const payload = await response.json();
  if (!payload?.data || payload.errors?.length) throw new RequestFailure(502);
  const tags = Array.isArray(payload.extensions?.cacheTags)
    ? (payload.extensions.cacheTags.filter((tag: unknown) => typeof tag === 'string') as string[])
    : undefined;
  return {
    data: payload.data as T,
    tags,
    cursor: response.headers.get('x-project-creator-event-id') ?? undefined,
  };
}

export function failureStatus(error: unknown) {
  return error instanceof RequestFailure ? error.status : 502;
}

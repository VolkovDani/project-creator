export const goGraphQL = 'http://127.0.0.1:8080/graphql';
export const backendPort = 3102;
export const nextBackend = {
  PROJECT_CREATOR_GRAPHQL_URL: `http://127.0.0.1:${backendPort}/graphql`,
  PROJECT_CREATOR_TOKEN: 'local-test-token-0123456789-0123456789',
};
export const goHeaders = { authorization: `Bearer ${nextBackend.PROJECT_CREATOR_TOKEN}` };

// Executed by Bun in the running frontend container. Keep credentials there and
// pass operation data on stdin so it cannot appear in Docker's command line.
import {readFileSync} from 'node:fs';

const {PROJECT_CREATOR_GRAPHQL_URL: endpoint, PROJECT_CREATOR_TOKEN: token} = process.env;
if (!endpoint || !token) process.exit(1);
const {query, variables, timeout = 210_000} = JSON.parse(readFileSync(0, 'utf8'));
const response = await fetch(endpoint, {
  method: 'POST',
  headers: {'content-type': 'application/json', authorization: `Bearer ${token}`},
  body: JSON.stringify({query, variables}),
  redirect: 'error',
  signal: AbortSignal.timeout(timeout),
});
if (response.status !== 200) process.exit(1);
console.log(await response.text());

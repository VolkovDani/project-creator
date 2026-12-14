import assert from 'node:assert/strict';
import {spawnSync} from 'node:child_process';
import {readFileSync} from 'node:fs';
import {test} from 'node:test';
import {fileURLToPath} from 'node:url';

const script = fileURLToPath(new URL('./compose-smoke.mjs', import.meta.url));
test('container smoke refuses an ordinary project before calling Docker or writing data', () => {
  const result = spawnSync(process.execPath, [script], {encoding: 'utf8', env: {...process.env, COMPOSE_PROJECT_NAME: 'production', COMPOSE_FILE: 'compose.yml:compose.smoke.yml'}});
  assert.equal(result.status, 1);
  assert.match(result.stderr, /COMPOSE_PROJECT_NAME must end in -smoke/);
});
test('real model container smoke requires an explicit opt-in', () => {
  const result = spawnSync(process.execPath, [script], {encoding: 'utf8', env: {...process.env, COMPOSE_PROJECT_NAME: 'project-creator-smoke', COMPOSE_FILE: 'compose.yml', REAL_MODEL_SMOKE: ''}});
  assert.equal(result.status, 1);
  assert.match(result.stderr, /explicitly opt in to real weights with REAL_MODEL_SMOKE=1/);
});

// Exercise the actual smoke entry point with deterministic HTTP, Docker and time.
// No subprocess launched by the smoke can reach Docker or a real model.
const fakeServices = String.raw`
import childProcess from 'node:child_process';
import timers from 'node:timers/promises';
import {syncBuiltinESMExports} from 'node:module';
import assert from 'node:assert/strict';
const mode = process.env.SMOKE_TEST_MODE;
let clock = 0, starts = 0, polls = 0;
Object.defineProperty(globalThis, 'performance', {value: {now: () => clock}});
childProcess.execFileSync = (file, args, options) => {
  assert.equal(file, 'docker');
  if (!args.includes('exec')) return Buffer.from('fixture');
  assert.deepEqual(args.slice(args.indexOf('exec'), -1), ['exec', '-T', 'frontend', 'bun', '-e']);
  assert.ok(!args.join(' ').includes('Synthetic smoke data only.'));
  return JSON.stringify(graphql(JSON.parse(options.input)));
};
timers.setTimeout = async milliseconds => { clock += (mode === 'timeout' || mode === 'index-timeout') ? 2_700_001 : milliseconds; };
syncBuiltinESMExports();
const requirements = [];
let project;
function analysis(status = 'completed') {
  return {id: 'run-a', status, outcome: status === 'completed' ? 'possible_collision' : '', stale: false, errorCode: '',
    sources: requirements.map(source => ({...source})), findings: status === 'completed' ? [{leftId: 'r1', rightId: 'r2', leftVersion: 1,
      rightVersion: 1, verdict: 'collision', explanation: 'Synthetic explanation.'}] : []};
}
globalThis.fetch = async (_url, options) => {
  if (options?.body) {
    console.error('Unexpected browser GraphQL request');
    process.exit(1);
  }
  return {status: 200, text: async () => '<html></html>'};
};
function graphql({query, variables}) {
  let data;
  if (query.includes('startProjectAnalysis(')) {
    starts++;
    assert.equal(starts, 1, 'polling must never start another analysis');
    data = {startProjectAnalysis: analysis('running')};
    if (mode === 'missing-id') delete data.startProjectAnalysis.id;
  } else if (query.includes('project(id:')) {
    data = {project, requirements, requirementIndex: requirements.map(item => ({requirementId: item.id, status: 'ready', version: 1})),
      projectAnalysis: analysis(), searchRequirements: requirements.map(item => ({requirementId: item.id, version: 1, sourceText: item.text}))};
  } else if (query.includes('projectAnalysis(')) {
    polls++;
    assert.deepEqual(variables, {project: 'p'});
    let result = analysis(mode === 'complete' && polls > 1 ? 'completed' : 'running');
    if (mode === 'failure') result = {...result, status: 'failed', errorCode: 'GENERATION_FAILED'};
    if (mode === 'swapped-run') result = {...analysis(), id: 'other-run'};
    if (mode === 'changed-source') result.sources[0].version = 2;
    data = {projectAnalysis: result};
  } else if (query.includes('createProject(')) {
    project = {id: 'p', name: variables.input.name, goal: variables.input.goal};
    data = {createProject: {project, fieldErrors: []}};
  } else if (query.includes('createRequirement(')) {
    const requirement = {id: 'r'+(requirements.length+1), version: 1, text: variables.input.text};
    requirements.push(requirement);
    data = {createRequirement: {requirement, fieldErrors: []}};
  } else if (query.includes('indexRequirement(')) {
    data = {indexRequirement: {requirementId: variables.requirement, status: mode === 'index-timeout' ? 'pending' : mode === 'complete' ? 'running' : 'ready', version: 1, errorCode: ''}};
  } else if (query.includes('requirementIndexByIds(')) {
    assert.equal(variables.project, 'p');
    assert.ok(requirements.some(row => row.id === variables.requirement));
    data = {requirementIndexByIds: [{requirementId: variables.requirement, status: 'ready', version: 1, errorCode: ''}]};
  } else if (query.includes('projects(')) {
    data = {projects: []};
  } else throw new Error('Unexpected diagnostic operation: '+query);
  return {data};
}
process.on('exit', () => console.log('FIXTURE_COUNTS '+JSON.stringify({starts, polls})));
`;
function asyncSmoke(mode) {
  const preload = 'data:text/javascript,'+encodeURIComponent(fakeServices);
  const result = spawnSync(process.execPath, ['--import', preload, script], {encoding: 'utf8', timeout: 10_000,
    env: {...process.env, COMPOSE_PROJECT_NAME: 'project-creator-smoke', COMPOSE_FILE: 'compose.yml:compose.smoke.yml', SMOKE_TEST_MODE: mode}});
  assert.ifError(result.error);
  const counts = JSON.parse(result.stdout.match(/FIXTURE_COUNTS (\{[^\n]+\})/)[1]);
  assert.equal(counts.starts, mode === 'index-timeout' ? 0 : 1, result.stderr);
  return {...result, counts};
}
test('container smoke waits for the same analysis to complete and validates its persisted snapshots', () => {
  const result = asyncSmoke('complete');
  assert.equal(result.status, 0, result.stderr);
  assert.equal(result.counts.polls, 2);
  assert.match(result.stdout, /Compose smoke passed/);
});
test('container smoke reports an asynchronous analysis failure without restarting it', () => {
  const result = asyncSmoke('failure');
  assert.equal(result.status, 1);
  assert.equal(result.counts.polls, 1);
  assert.match(result.stderr, /Analysis failed: GENERATION_FAILED/);
});
test('container smoke rejects another run instead of accepting its completed result', () => {
  const result = asyncSmoke('swapped-run');
  assert.equal(result.status, 1);
  assert.equal(result.counts.polls, 1);
  assert.match(result.stderr, /run changed/i);
});
test('container smoke requires the id of an asynchronous analysis', () => {
  const result = asyncSmoke('missing-id');
  assert.equal(result.status, 1);
  assert.equal(result.counts.polls, 0);
  assert.match(result.stderr, /analysis.*id/i);
});
test('container smoke rejects a changed source snapshot while analysis is still running', () => {
  const result = asyncSmoke('changed-source');
  assert.equal(result.status, 1);
  assert.equal(result.counts.polls, 1);
  assert.match(result.stderr, /source snapshot/i);
});
test('container smoke bounds the asynchronous wait using monotonic time', () => {
  const result = asyncSmoke('timeout');
  assert.equal(result.status, 1);
  assert.ok(result.counts.polls <= 1);
  assert.match(result.stderr, /timed out/i);
});
test('container smoke stops before analysis when indexing remains pending past its deadline', () => {
  const result = asyncSmoke('index-timeout');
  assert.equal(result.status, 1);
  assert.match(result.stderr, /Indexing timed out for r1/);
});

test('the Compose client uses server credentials and refuses redirects and unauthenticated calls', () => {
  const client = readFileSync(new URL('../runtime/setup/graphql.mjs', import.meta.url), 'utf8');
  const input = JSON.stringify({query: '{projects{id}}', variables: {}, timeout: 5000});
  const env = {PROJECT_CREATOR_GRAPHQL_URL: 'http://backend:8080/graphql', PROJECT_CREATOR_TOKEN: 'synthetic-token'};
  const stub = `
    import assert from 'node:assert/strict';
    globalThis.fetch = async (url, options) => {
      assert.equal(url, 'http://backend:8080/graphql');
      assert.equal(options.headers.authorization, 'Bearer synthetic-token');
      assert.equal(options.method, 'POST');
      assert.equal(options.redirect, 'error');
      assert.ok(options.signal instanceof AbortSignal);
      assert.deepEqual(JSON.parse(options.body), {query: '{projects{id}}', variables: {}});
      return Response.json({data: {projects: []}});
    };
  `;
  const run = (env) => spawnSync(process.execPath, ['--input-type=module', '-e', stub + client], {input, env, encoding: 'utf8'});
  const success = run(env);
  assert.equal(success.status, 0, success.stderr);
  assert.deepEqual(JSON.parse(success.stdout), {data: {projects: []}});
  const rejected = run({...env, PROJECT_CREATOR_TOKEN: ''});
  assert.notEqual(rejected.status, 0);
  assert.equal(rejected.stdout + rejected.stderr, '');
});

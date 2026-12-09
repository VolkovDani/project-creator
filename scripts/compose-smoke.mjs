// Run only against a dedicated clean Compose project. Requires Node.js 26.
// The default CI stack uses a deterministic Ollama fixture; real weights are opt-in.
import assert from 'node:assert/strict';
import {execFileSync} from 'node:child_process';
import {readFileSync} from 'node:fs';
import {setTimeout as delay} from 'node:timers/promises';

const base = process.env.SMOKE_URL || `http://127.0.0.1:${process.env.APP_PORT || '3000'}`;
const client = readFileSync(new URL('../runtime/setup/graphql.mjs', import.meta.url), 'utf8');
const projectName = process.env.COMPOSE_PROJECT_NAME;
assert.ok(projectName?.endsWith('-smoke'), 'COMPOSE_PROJECT_NAME must end in -smoke; use a disposable, clean test stack');
const fixtureMode = (process.env.COMPOSE_FILE || '').split(':').some(path => /(^|\/)compose\.smoke\.yml$/.test(path));
assert.ok(fixtureMode || process.env.REAL_MODEL_SMOKE === '1', 'Use compose.smoke.yml or explicitly opt in to real weights with REAL_MODEL_SMOKE=1');
const envFileArgs = process.env.COMPOSE_ENV_FILE ? ['--env-file', process.env.COMPOSE_ENV_FILE] : [];
const compose = (...args) => execFileSync('docker', ['compose', ...envFileArgs, ...args], {stdio: 'inherit', timeout: 240_000});
compose('version');

async function graphql(query, variables = {}, timeout = 210_000) {
  const response = execFileSync('docker', ['compose', ...envFileArgs, 'exec', '-T', 'frontend', 'bun', '-e', client], {
    input: JSON.stringify({query, variables, timeout}), encoding: 'utf8', stdio: 'pipe', timeout: timeout + 5000,
  });
  const body = JSON.parse(response);
  assert.ok(!body.errors, 'GraphQL rejected the operation');
  assert.ok(body.data, 'GraphQL returned no data');
  return body.data;
}

async function ready() {
  const deadline = Date.now() + 120_000;
  while (true) {
    try { await graphql('{projects(limit:1,offset:0){id}}', {}, 5000); return; }
    catch (error) { if (Date.now() >= deadline) throw error; await delay(1000); }
  }
}

await ready();
assert.equal((await graphql('{projects(limit:1,offset:0){id}}')).projects.length, 0, 'Smoke test requires an empty database; refusing to add fixtures to existing data');
const homepage = await fetch(base, {signal: AbortSignal.timeout(10_000)});
assert.equal(homepage.status, 200, 'Frontend homepage is unavailable');
assert.match(await homepage.text(), /<html/);

const input = {name: 'Compose smoke test', goal: 'Проверка локального сценария без облачных API.', description: 'Synthetic smoke data only.'};
const created = await graphql('mutation($input:ProjectInput!){createProject(input:$input){project{id name goal} fieldErrors{code}}}', {input});
assert.deepEqual(created.createProject.fieldErrors, []);
const project = created.createProject.project;
assert.ok(project?.id, 'Project was not created');
const texts = ['При любом заказе оплата разрешена только банковской картой. Другие способы запрещены.', 'При любом заказе оплата разрешена только наличными. Другие способы запрещены.'];
const requirements = [];
for (const text of texts) {
  const data = await graphql('mutation($input:CreateRequirementInput!){createRequirement(input:$input){requirement{id version text} fieldErrors{code}}}', {input: {projectId: project.id, text}});
  assert.deepEqual(data.createRequirement.fieldErrors, []);
  assert.ok(data.createRequirement.requirement?.id, 'Requirement was not created');
  requirements.push(data.createRequirement.requirement);
}
for (const requirement of requirements) {
  const data = await graphql('mutation($project:ID!,$requirement:ID!){indexRequirement(projectId:$project,requirementId:$requirement){requirementId status version errorCode}}', {project: project.id, requirement: requirement.id});
  let index = data.indexRequirement;
  const deadline = performance.now() + 120_000;
  while (true) {
    assert.equal(index?.requirementId, requirement.id, 'Index result belongs to a different requirement or is missing');
    assert.equal(index.version, requirement.version, 'Requirement version changed while indexing');
    if (index.status !== 'pending' && index.status !== 'running') break;
    await delay(1000);
    const remaining = Math.floor(deadline - performance.now());
    assert.ok(remaining > 0, 'Indexing timed out for ' + requirement.id);
    const states = await graphql('query($project:ID!,$requirement:ID!){requirementIndexByIds(projectId:$project,requirementIds:[$requirement]){requirementId status version errorCode}}',
      {project: project.id, requirement: requirement.id}, remaining);
    [index] = states.requirementIndexByIds;
  }
  assert.equal(index.status, 'ready', `Indexing failed: ${index.errorCode}`);
}
const analysisFields = 'id status outcome stale errorCode findings{leftId rightId leftVersion rightVersion verdict explanation} sources{id version text}';
const known = new Map(requirements.map(requirement => [requirement.id, requirement]));
function validateSourceSnapshots(sources) {
  assert.equal(sources.length, requirements.length, 'Analysis source snapshot changed');
  assert.equal(new Set(sources.map(source => source.id)).size, requirements.length, 'Analysis source snapshot contains duplicate sources');
  for (const source of sources) assert.deepEqual(source, known.get(source.id), 'Analysis source snapshot changed');
}
const started = await graphql(`mutation($project:ID!){startProjectAnalysis(projectId:$project,mode:"all"){${analysisFields}}}`, {project: project.id});
let analysis = started.startProjectAnalysis;
if (analysis.status === 'running') {
  assert.ok(typeof analysis.id === 'string' && analysis.id, 'Running analysis is missing its ID; cannot safely poll it');
  const runID = analysis.id;
  // Twenty sequential pairs can each take up to 120 seconds on real hardware.
  const deadline = performance.now() + 45 * 60_000;
  while (analysis.status === 'running') {
    assert.equal(analysis.stale, false, 'Analysis became stale while waiting');
    validateSourceSnapshots(analysis.sources);
    const remaining = deadline - performance.now();
    assert.ok(remaining > 0, 'Analysis timed out; progress remains saved in the project');
    await delay(Math.min(1000, remaining));
    analysis = (await graphql(`query($project:ID!){projectAnalysis(projectId:$project){${analysisFields}}}`, {project: project.id})).projectAnalysis;
    assert.equal(analysis?.id, runID, 'Analysis run changed while waiting; refusing another attempt\'s result');
  }
}
assert.equal(analysis.status, 'completed', `Analysis failed: ${analysis.errorCode}`);
assert.equal(analysis.outcome, 'possible_collision');
assert.equal(analysis.stale, false);
validateSourceSnapshots(analysis.sources);
assert.ok(analysis.findings.some(finding => finding.verdict === 'collision'), 'Known collision was not reported');
for (const finding of analysis.findings) {
  assert.ok(known.has(finding.leftId) && known.has(finding.rightId), 'Analysis invented a source');
  assert.equal(finding.leftVersion, 1); assert.equal(finding.rightVersion, 1);
  assert.ok(finding.explanation.trim());
}
console.log('Created project, requirements, embeddings and versioned collision analysis through the internal backend API.');

// Restart the database first, wait for readiness, then restart the backend. No volume deletion.
compose('restart', 'postgres');
compose('up', '-d', '--wait', '--wait-timeout', '120', 'postgres');
compose('restart', 'backend');
compose('up', '-d', '--wait', '--wait-timeout', '120');
await ready();
const persisted = await graphql(`query($project:ID!){project(id:$project){id name goal} requirements(projectId:$project,limit:20,offset:0){id version text} requirementIndex(projectId:$project,limit:20,offset:0){requirementId status version} projectAnalysis(projectId:$project){${analysisFields}} searchRequirements(projectId:$project,text:"оплата заказа",limit:5){requirementId version sourceText}}`, {project: project.id});
assert.deepEqual(persisted.project, project, 'Project was lost after restart');
assert.deepEqual(persisted.requirements.toSorted((a, b) => a.id.localeCompare(b.id)), requirements.toSorted((a, b) => a.id.localeCompare(b.id)), 'Requirements changed after restart');
assert.deepEqual(persisted.projectAnalysis, analysis, 'Analysis or source snapshots changed after restart');
assert.equal(persisted.requirementIndex.length, 2);
assert.ok(persisted.requirementIndex.every(index => index.status === 'ready' && index.version === 1));
assert.equal(persisted.searchRequirements.length, 2, 'Stored vectors are not searchable after restart');
for (const hit of persisted.searchRequirements) {
  assert.equal(hit.version, 1);
  assert.equal(hit.sourceText, known.get(hit.requirementId)?.text);
}
console.log('Compose smoke passed: project, source versions, vectors and analysis survived PostgreSQL/backend restart.');

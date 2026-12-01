import assert from 'node:assert/strict';
import fs from 'node:fs';
import { test } from 'node:test';
import {
  type AnalysisPairView,
  type AnalysisRun,
  canRetryPairs,
  groupPairs,
} from '../lib/analysis.ts';
import {
  getLayaPools,
  layaPairErrorMessageKey,
  parseLayaPreclassification,
} from '../lib/analysisLaya.ts';

const left = { id: 'left', version: 1, text: 'First saved source' };
const right = { id: 'right', version: 2, text: 'Second saved source' };
const pair = (id: string, position: number, status: string, verdict = ''): AnalysisPairView => ({
  id,
  position,
  status,
  left,
  right,
  verdict,
  explanation: verdict ? 'An explanation' : '',
  errorCode: '',
  selectionReasons: [],
  similarityScore: null,
  resultOrigin: 'model',
  reusedFrom: '',
  checkedAt: '',
  layaStatus: '',
  layaErrorCode: '',
  preclassification: null,
  layaCheckedAt: null,
  generatorProfile: 'g',
});
const run = (pairs: AnalysisPairView[], overrides: Partial<AnalysisRun> = {}): AnalysisRun => ({
  mode: 'related',
  similarityThreshold: 0.65,
  selectionProfile: 'selection',
  possiblePairs: 100,
  notSelectedPairs: 90,
  duplicatePairs: 0,
  reusedPairs: 0,
  newPairs: 0,
  completedPairs: 0,
  pendingPairs: 0,
  runningPairs: 0,
  failedPairs: pairs.filter((pair) => pair.status === 'failed').length,
  collisionPairs: 0,
  compatiblePairs: 0,
  insufficientPairs: 0,
  layaPendingPairs: 0,
  layaRunningPairs: 0,
  layaCompletedPairs: 0,
  layaFailedPairs: 0,
  layaSkippedPairs: 0,
  classifierProfile: '',
  generatorProvenance: '{}',
  id: 'run',
  projectId: 'project',
  status: 'running',
  stage: 'comparing',
  totalPairs: pairs.length,
  processedPairs: 0,
  activePairId: '',
  outcome: '',
  errorCode: '',
  reasonCode: '',
  missingRequirementIds: [],
  createdAt: 'now',
  completedAt: '',
  deletionScheduledFor: null,
  stale: false,
  generatorProfile: 'g',
  embeddingProfile: 'e',
  sources: [left, right],
  findings: [],
  pairs,
  ...overrides,
});

test('pairs are grouped by verdict and processing state with stable candidate order', () => {
  const value = run([
    pair('later', 3, 'completed', 'collision'),
    pair('running', 4, 'running'),
    pair('earlier', 1, 'completed', 'collision'),
    pair('compatible', 2, 'completed', 'compatible'),
    pair('pending', 5, 'pending'),
    pair('insufficient', 6, 'completed', 'insufficient'),
    pair('failed', 7, 'failed'),
  ]);
  const groups = groupPairs(value);
  assert.deepEqual(
    groups.map((group) => group.key),
    ['collision', 'duplicate', 'compatible', 'insufficient', 'pending', 'failed'],
  );
  assert.deepEqual(
    groups.map((group) => group.pairs.map((item) => item.id)),
    [
      ['earlier', 'later'],
      [],
      ['compatible'],
      ['insufficient'],
      ['running', 'pending'],
      ['failed'],
    ],
  );
  assert.equal(value.pairs[0].id, 'later', 'grouping does not mutate the API snapshot');
});

test('a completed pair moves out of pending without duplicating its card', () => {
  const checking = pair('pair', 0, 'running');
  const before = groupPairs(run([checking]));
  assert.equal(before.find((group) => group.key === 'pending')?.pairs.length, 1);
  const after = groupPairs(
    run([
      {
        ...checking,
        status: 'completed',
        verdict: 'compatible',
        explanation: 'No contradiction found',
      },
    ]),
  );
  assert.equal(after.find((group) => group.key === 'pending')?.pairs.length, 0);
  assert.equal(after.find((group) => group.key === 'compatible')?.pairs.length, 1);
  assert.equal(after.flatMap((group) => group.pairs).length, 1);
});

test('legacy findings keep the saved source texts and exact versions', () => {
  const groups = groupPairs(
    run([], {
      status: 'completed',
      findings: [
        {
          leftId: 'left',
          rightId: 'right',
          leftVersion: 1,
          rightVersion: 2,
          verdict: 'collision',
          explanation: 'A legacy finding',
        },
      ],
    }),
  );
  assert.equal(groups[0].pairs.length, 1);
  assert.deepEqual(groups[0].pairs[0].left, left);
  assert.deepEqual(groups[0].pairs[0].right, right);
  assert.equal(groups[0].pairs[0].explanation, 'A legacy finding');
});

test('only a current stopped run with failed pairs can resume failed work', () => {
  const failed = run([pair('failed', 0, 'failed')], { status: 'failed', stage: 'finished' });
  assert.equal(canRetryPairs(failed), true);
  assert.equal(canRetryPairs({ ...failed, deletionScheduledFor: '2026-12-03T12:00:00Z' }), false);
  assert.equal(canRetryPairs({ ...failed, stale: true }), false);
  assert.equal(canRetryPairs({ ...failed, status: 'running' }), false);
  assert.equal(canRetryPairs({ ...failed, errorCode: 'REPLACED' }), false);
  assert.equal(
    canRetryPairs(run([pair('done', 0, 'completed', 'collision')], { status: 'completed' })),
    false,
  );
});

test('analysis, proposal and chat limit translations have matching interpolation parameters', () => {
  const ru = JSON.parse(
    fs.readFileSync(new URL('../../contracts/i18n/ru.json', import.meta.url), 'utf8'),
  ) as Record<string, string>;
  const en = JSON.parse(
    fs.readFileSync(new URL('../../contracts/i18n/en.json', import.meta.url), 'utf8'),
  ) as Record<string, string>;
  const keys = (dict: Record<string, string>) =>
    Object.keys(dict)
      .filter(
        (key) =>
          key.startsWith('analysis.') ||
          key.startsWith('externalProposals.') ||
          key.startsWith('validation.proposal') ||
          key.startsWith('chatLimits.'),
      )
      .sort();
  assert.deepEqual(keys(ru), keys(en));
  for (const key of keys(ru)) {
    const params = (text: string) =>
      [...text.matchAll(/\{(\w+)\}/g)].map((match) => match[1]).sort();
    assert.deepEqual(params(ru[key]), params(en[key]), key);
  }
  assert.equal(ru['analysis.progress'], 'Обработано {processed} из {total}');
  assert.equal(en['analysis.progress'], 'Processed {processed} of {total}');
});

test('group counts and retry depend on full aggregates, not the displayed page', () => {
  const value = run([pair('one', 0, 'completed', 'compatible')], {
    status: 'failed',
    totalPairs: 4950,
    failedPairs: 40,
    pendingPairs: 4900,
    runningPairs: 1,
    collisionPairs: 2,
    compatiblePairs: 6,
    insufficientPairs: 1,
  });
  const groups = groupPairs(value);
  assert.deepEqual(
    groups.map((group) => group.count),
    [2, 0, 6, 1, 4901, 40],
  );
  assert.equal(canRetryPairs(value), true);
});

test('duplicates have their own global group and preserve exact-text versus model origin', () => {
  const exact = {
    ...pair('exact', 0, 'completed', 'duplicate'),
    resultOrigin: 'exact_text_v1',
    selectionReasons: ['exact_text'],
    similarityScore: null,
  };
  const semantic = {
    ...pair('semantic', 1, 'completed', 'duplicate'),
    resultOrigin: 'model',
    selectionReasons: ['semantic_similarity'],
    similarityScore: 0.81,
  };
  const groups = groupPairs(run([exact, semantic], { duplicatePairs: 17 }));
  assert.equal(groups.find((group) => group.key === 'duplicate')?.count, 17);
  assert.deepEqual(
    groups.find((group) => group.key === 'duplicate')?.pairs.map((pair) => pair.resultOrigin),
    ['exact_text_v1', 'model'],
  );
});

test('Laya preclassification is parsed as a suggestion with three distinct decision pools', () => {
  const suggestion = parseLayaPreclassification(
    '{"decision":"uncertain","scores":{"related":0.2,"unrelated":0.3,"uncertain":0.5}}',
  );
  assert.deepEqual(suggestion, {
    decision: 'uncertain',
    scores: { related: 0.2, unrelated: 0.3, uncertain: 0.5 },
  });
  assert.equal(parseLayaPreclassification(null), null);
  assert.equal(parseLayaPreclassification('{"decision":"collision","scores":{}}'), null);
  assert.equal(
    parseLayaPreclassification(
      '{"decision":"related","scores":{"related":1.2,"unrelated":0,"uncertain":0}}',
    ),
    null,
  );
});

test('oversized Laya input maps to a dedicated localized pair error', () => {
  assert.equal(layaPairErrorMessageKey('LAYA_INPUT_TOO_LONG'), 'analysis.pair.layaSkippedTooLong');
  assert.equal(
    layaPairErrorMessageKey('LAYA_SUMMARY_UNAVAILABLE'),
    'analysis.pair.layaPreviewMissing',
  );
  assert.equal(layaPairErrorMessageKey('OTHER_ERROR'), null);
});

test('Laya and model work are shown in separate pools and active counters', () => {
  assert.deepEqual(
    getLayaPools({
      layaPendingPairs: 4,
      layaRunningPairs: 2,
      layaCompletedPairs: 8,
      layaFailedPairs: 1,
      completedPairs: 5,
      runningPairs: 2,
      failedPairs: 3,
    }),
    {
      awaitingLaya: 6,
      awaitingModel: 1,
      completed: 5,
      layaRunning: 2,
      modelRunning: 2,
      layaFailed: 1,
      layaSkipped: 0,
      modelFailed: 3,
    },
  );
  assert.equal(
    getLayaPools({
      layaPendingPairs: 0,
      layaRunningPairs: 0,
      layaCompletedPairs: 2,
      layaFailedPairs: 0,
      completedPairs: 4,
      runningPairs: 0,
      failedPairs: 0,
    }).awaitingModel,
    0,
  );
});

test('oversized previews skip Laya without withholding model work or inflating failures', () => {
  assert.deepEqual(
    getLayaPools({
      layaPendingPairs: 1,
      layaRunningPairs: 1,
      layaCompletedPairs: 3,
      layaFailedPairs: 0,
      layaSkippedPairs: 2,
      pendingPairs: 4,
      completedPairs: 2,
      runningPairs: 2,
      failedPairs: 1,
    }),
    {
      awaitingLaya: 2,
      awaitingModel: 4,
      completed: 2,
      layaRunning: 1,
      modelRunning: 2,
      layaFailed: 0,
      layaSkipped: 2,
      modelFailed: 1,
    },
  );
});

test('model failures remain visible when Laya has more warnings than failed pairs', () => {
  assert.equal(
    getLayaPools({
      layaPendingPairs: 0,
      layaRunningPairs: 0,
      layaCompletedPairs: 2,
      layaFailedPairs: 2,
      pendingPairs: 0,
      completedPairs: 2,
      runningPairs: 0,
      failedPairs: 1,
    }).modelFailed,
    1,
  );
});

test('Laya summary readiness failure explains preparation and retry', () => {
  assert.equal(
    layaPairErrorMessageKey('LAYA_SUMMARY_UNAVAILABLE'),
    'analysis.pair.layaPreviewMissing',
  );
});

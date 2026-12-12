import assert from 'node:assert/strict';
import { test } from 'node:test';
import {
  indexStatus,
  mentionFromParams,
  mentionRange,
  requirementAnchor,
  requirementURL,
} from '../lib/rag.ts';

test('source URLs select the project and requirement safely across pages', () => {
  assert.equal(
    requirementURL('project/one', 'a/#? b'),
    '/projects/project%2Fone/requirements?requirement=a%2F%23%3F%20b#requirement-a%2F%23%3F%20b',
  );
});
test('index from an old requirement version is shown as pending', () => {
  assert.equal(indexStatus({ version: 1, status: 'ready' }, 2), 'pending');
  assert.equal(indexStatus({ version: 2, status: 'ready' }, 2), 'ready');
  assert.equal(indexStatus({ version: 2, status: 'failed' }, 2), 'failed');
  assert.equal(indexStatus(undefined, 1), 'pending');
});
test('source fragment cannot introduce another URL', () => {
  assert.equal(requirementAnchor('a/#? b'), '#requirement-a%2F%23%3F%20b');
});

test('queued and running indexing are distinct from ready and stale versions', () => {
  assert.equal(indexStatus({ version: 2, status: 'queued' }, 2), 'pending');
  assert.equal(indexStatus({ version: 2, status: 'running' }, 2), 'running');
  assert.equal(indexStatus({ version: 1, status: 'running' }, 2), 'pending');
});

test('candidate links select a versioned code point range', () => {
  assert.equal(
    requirementURL('p', 'r', { sourceVersion: 2, start: 3, end: 5 }),
    '/projects/p/requirements?requirement=r&version=2&start=3&end=5#requirement-r',
  );
});

test('only the exact source revision can highlight the second mention after an emoji', () => {
  const revision = { version: 2, text: '😀 ЭЦП и ЭЦП' };
  const mention = { version: 2, start: 8, end: 11 };
  assert.deepEqual(mentionRange(revision, mention), { start: 8, end: 11 });
  assert.equal(mentionRange({ ...revision, version: 1 }, mention), undefined);
  assert.equal(mentionRange({ ...revision, version: 3 }, mention), undefined);
  assert.equal(mentionRange(undefined, mention), undefined);
  assert.equal(mentionRange(revision, { ...mention, end: 12 }), undefined);
});

test('a blank or invalid offset does not become a historical source link', () => {
  const parse = (query: string) => mentionFromParams(new URLSearchParams(query));
  assert.deepEqual(parse('version=1&start=0&end=3'), { version: 1, start: 0, end: 3 });
  for (const start of ['', ' ', '-1', '1.5', '0x1', '3', '4']) {
    assert.equal(parse(`version=1&start=${start}&end=3`), undefined);
  }
  assert.equal(parse('version=1&end=3'), undefined);
  assert.equal(parse('version=1'), undefined);
  assert.equal(parse('start=0&end=3'), undefined);
});

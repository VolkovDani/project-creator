import assert from 'node:assert/strict';
import test from 'node:test';
import { batchRequirementIdentifiers } from '../lib/requirementIdentifierBatch.ts';

test('coalesces overlapping visible IDs into bounded requests', async () => {
  const calls: string[][] = [];
  const load = batchRequirementIdentifiers(async (ids) => {
    calls.push(ids);
    return ids.map((id) => ({ id, identifier: id === 'r4' ? null : id.toUpperCase() }));
  }, 2);
  const [first, second] = await Promise.all([load(['r1', 'r2']), load(['r2', 'r3', 'r4'])]);
  assert.deepEqual(calls, [
    ['r1', 'r2'],
    ['r3', 'r4'],
  ]);
  assert.equal(first.get('r1'), 'R1');
  assert.equal(second.get('r3'), 'R3');
  assert.equal(second.has('r4'), false);
});

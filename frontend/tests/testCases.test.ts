import assert from 'node:assert/strict';
import test from 'node:test';
import examples from '../../contracts/test-case.fixtures.json' with { type: 'json' };
import { checkCaseText } from '../lib/testCaseValidation.ts';

test('test case fields agree with shared Go validation examples', () => {
  const fixtures = examples as Array<{
    field: Parameters<typeof checkCaseText>[0];
    value: string;
    normalized: string;
    error: string | null;
  }>;
  for (const { field, value, normalized, error } of fixtures) {
    const result = checkCaseText(field, value);
    assert.equal(result.normalized, normalized, field);
    assert.equal(result.code ?? null, error, field);
  }
});

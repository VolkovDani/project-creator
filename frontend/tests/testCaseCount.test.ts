import assert from 'node:assert/strict';
import test from 'node:test';
import { caseCount } from '../app/projects/[id]/test-cases/TestCaseList.tsx';
import { InfiniteStore } from '../lib/infinite.ts';

test('requirement badge distinguishes an incomplete list from a total, including zero', async () => {
  const cases = new InfiniteStore<{ id: string }>('cases', [], undefined, true);
  const page = (ids: string[], hasNextPage: boolean) => ({
    edges: ids.map((id) => ({ node: { id }, cursor: id })),
    pageInfo: { hasNextPage, endCursor: ids.at(-1) },
  });
  assert.equal(caseCount(cases.snapshot()), undefined);
  await cases.loadFirst(async () => page(['a', 'b'], true));
  assert.equal(caseCount(cases.snapshot()), '2+');
  await cases.loadMore(async () => page(['b', 'c'], false));
  assert.equal(caseCount(cases.snapshot()), '3');
  const refresh = cases.refresh(async () => page([], false));
  assert.equal(caseCount(cases.snapshot()), undefined);
  await refresh;
  assert.equal(caseCount(cases.snapshot()), '0');
  await assert.rejects(
    cases.refresh(async () => {
      throw Error('offline');
    }),
  );
  assert.equal(caseCount(cases.snapshot()), undefined);
});

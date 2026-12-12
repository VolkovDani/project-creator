import assert from 'node:assert/strict';
import test from 'node:test';
import { renderToStaticMarkup } from 'react-dom/server';
import english from '../../contracts/i18n/en.json' with { type: 'json' };
import russian from '../../contracts/i18n/ru.json' with { type: 'json' };
import requirement from '../../contracts/requirement.json' with { type: 'json' };
import {
  decisionInput,
  type Review,
  ReviewCard,
  RunControls,
} from '../app/projects/[id]/analysis/gitlab/Review.tsx';
import { t } from '../lib/i18n.ts';

const url = 'https://gitlab.example/team/app/-/issues/45';
const review: Review = {
  id: 'check-1',
  issue: '123#45',
  title: 'Send receipts',
  url,
  checkedAt: '2026-12-11T03:00:00Z',
  updatedAt: '2026-12-10T12:00:00Z',
  verdict: 'collision',
  question: 'Which channel?',
  conflicts: [
    {
      requirementId: 'rule+one',
      identifier: 'R-9',
      version: 3,
      requirementQuote: 'Send by SMS',
      explanation: 'The channels differ.',
      quote: 'Send by email',
      url: `${url}#note_5`,
    },
  ],
  proposals: [
    {
      id: 'proposal',
      status: 'pending_review',
      text: 'Send by email only.',
      quote: 'email only',
      url: `${url}#note_6`,
      question: 'What about SMS?',
      requirementId: 'rule+one',
    },
  ],
};

function render(item = review) {
  return renderToStaticMarkup(<ReviewCard projectId="demo" locale="en" review={item} />);
}

test('GitLab shows issue and comment links, both conflict quotes and the exact requirement revision', () => {
  const html = render();
  for (const text of [
    '123#45',
    'Send receipts',
    'Which channel?',
    'The channels differ.',
    'Send by SMS',
    'Send by email',
    'R-9',
    'Version 3',
    t('en', 'gitlab.verdict.collision'),
    'What about SMS?',
    'Send by email only.',
    'email only',
  ])
    assert.ok(html.includes(text), text);
  for (const href of [
    url,
    `${url}#note_5`,
    `${url}#note_6`,
    '/projects/demo/test-cases/source?requirement=rule%2Bone&amp;version=3',
  ])
    assert.ok(html.includes(`href="${href}"`), href);
  assert.ok(html.includes('<textarea'));
  assert.ok(html.includes('value="rule+one"'));
  for (const action of ['accept', 'link', 'reject'])
    assert.ok(html.includes(t('en', `gitlab.${action}`)));
});

test('GitLab recorded decisions stay visible without resubmission controls', () => {
  for (const status of ['accepted', 'linked', 'rejected']) {
    const html = render({
      ...review,
      proposals: [{ ...review.proposals[0], status, requirementId: 'req-8' }],
    });
    assert.ok(html.includes(t('en', `gitlab.proposal.${status}`)));
    assert.ok(html.includes('Send by email only.'));
    assert.equal(html.includes('requirement=req-8'), status !== 'rejected');
    assert.doesNotMatch(html, /<textarea|<button/);
  }
});

test('GitLab never renders active content or credential-bearing source links', () => {
  const html = render({
    ...review,
    title: '<script>run()</script>',
    url: 'javascript:alert(1)',
    proposals: [{ ...review.proposals[0], url: 'https://token@host/path' }],
  });
  assert.doesNotMatch(html, /javascript:|<script>|token@/);
});

test('GitLab schedule, source scope, run outcome and manual controls reflect server state', () => {
  const data = {
    configured: true,
    sources: ['123', 'epic:15:3'],
    schedule: '03:00 UTC',
    lastRun: review.checkedAt,
    status: 'partial',
    checked: 7,
    failed: 1,
    created: 4,
  };
  const controls = (configured: boolean, status: string, warning = '') =>
    renderToStaticMarkup(
      <RunControls projectId="demo" locale="ru" data={{ ...data, configured, status, warning }} />,
    );
  const html = controls(true, 'partial');
  for (const text of [
    '123',
    'epic:15:3',
    '03:00 UTC',
    t('ru', 'gitlab.status.partial'),
    t('ru', 'gitlab.counts', { checked: 7, failed: 1, created: 4 }),
    t('ru', 'gitlab.run'),
  ])
    assert.ok(html.includes(text), text);
  assert.doesNotMatch(html, /role="alert"/);
  for (const warning of ['source', 'analysis', 'outdated', 'storage']) {
    const failed = controls(true, 'failed', warning);
    assert.ok(failed.includes(t('ru', `gitlab.warning.${warning}`)), warning);
    assert.match(failed, /role="alert"/);
    assert.doesNotMatch(failed, /<button[^>]*disabled/);
  }
  assert.match(controls(true, 'running'), /<button[^>]*disabled/);
  assert.doesNotMatch(controls(false, 'idle'), /<button/);
});

test('GitLab decisions only send the fields relevant to the selected action', () => {
  const identity = { projectId: 'demo', reviewId: 'r', proposalId: 'p' };
  const draft = { text: '  Edited proposal  ', requirementId: ' req-2 ' };
  assert.deepEqual(decisionInput(identity, 'accept', draft), {
    ...identity,
    decision: 'accept',
    text: 'Edited proposal',
  });
  assert.deepEqual(decisionInput(identity, 'reject', draft), { ...identity, decision: 'reject' });
  assert.deepEqual(decisionInput(identity, 'link', draft), {
    ...identity,
    decision: 'link',
    requirementId: 'req-2',
  });
});

test('GitLab review strings cover both languages, matching parameters and every server status', () => {
  const keys = (dictionary: Record<string, string>) =>
    Object.keys(dictionary)
      .filter((key) => key.startsWith('gitlab.'))
      .sort();
  const en: Record<string, string> = english;
  const ru: Record<string, string> = russian;
  const params = (value: string) => value.match(/\{\w+\}/g)?.sort() ?? [];
  assert.deepEqual(keys(en), keys(ru));
  for (const key of keys(en)) assert.deepEqual(params(en[key]), params(ru[key]), key);
  for (const [prefix, values] of Object.entries({
    warning: ['source', 'analysis', 'outdated', 'storage'],
    status: ['idle', 'running', 'completed', 'partial', 'failed'],
    verdict: ['collision', 'insufficient', 'compatible', 'no_baseline'],
    proposal: ['pending_review', 'accepted', 'rejected', 'linked'],
    action: ['busy', 'invalid', 'unavailable', 'conflict', 'failed'],
  }))
    for (const value of values) assert.ok(en[`gitlab.${prefix}.${value}`], value);
});

test('GitLab blocks oversized requirement edits while leaving reject and link available', () => {
  const max = requirement.fields.text.maxLength;
  const html = render({
    ...review,
    proposals: [{ ...review.proposals[0], text: 'x'.repeat(max + 1) }],
  });
  assert.ok(html.includes(t('en', 'validation.maxLength', { max })));
  assert.match(html, /<button[^>]*disabled[^>]*>Accept and create requirement/);
  assert.equal(html.match(/<button[^>]*disabled/g)?.length, 1);
});

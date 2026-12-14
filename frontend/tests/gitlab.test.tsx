import assert from 'node:assert/strict';
import test from 'node:test';
import { renderToStaticMarkup } from 'react-dom/server';
import english from '../../contracts/i18n/en.json' with { type: 'json' };
import russian from '../../contracts/i18n/ru.json' with { type: 'json' };
import requirement from '../../contracts/requirement.json' with { type: 'json' };
import { AccessContext } from '../app/components/Access.tsx';
import { CommentEditor } from '../app/projects/[id]/analysis/gitlab/CommentEditor.tsx';
import {
  DecisionForm,
  decisionInput,
  type Review,
  ReviewCard,
  RunControls,
} from '../app/projects/[id]/analysis/gitlab/Review.tsx';
import { SourceSettings } from '../app/projects/[id]/analysis/gitlab/SourceSettings.tsx';
import { t } from '../lib/i18n.ts';

const url = 'https://gitlab.example/team/app/-/issues/45';
const review: Review = {
  id: 'check-1',
  canDecide: true,
  commentUrl: '',
  commentText: '',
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

function render(item = review, admin = false) {
  return renderToStaticMarkup(
    <ReviewCard projectId="demo" locale="en" review={item} admin={admin} onComment={() => {}} />,
  );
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
  assert.doesNotMatch(html, /<textarea|<input/);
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

const summary = {
  configured: true,
  admin: true,
  canPublish: true,
  users: ['Alex'],
  reviewUsers: ['Alex'],
  bindings: [
    {
      source: '123',
      name: 'team/app',
      url: 'https://gitlab.example/team/app',
      access: 'admin',
      grants: [{ user: 'Alex', access: 'read' }],
    },
    { source: 'epic:15:3', name: 'Returns', url: '', access: 'admin', grants: [] },
  ],
  sources: ['123', 'epic:15:3'],
  schedule: '03:00 UTC',
  lastRun: review.checkedAt,
  status: 'partial',
  warning: '',
  checked: 7,
  failed: 1,
  created: 4,
};

test('GitLab schedule, source scope, run outcome and manual controls reflect server state', () => {
  const controls = (configured: boolean, status: string, warning = '', admin = true) =>
    renderToStaticMarkup(
      <RunControls
        locale="ru"
        data={{ ...summary, configured, status, warning, admin }}
        onSources={() => {}}
        onRun={() => {}}
      />,
    );
  const html = controls(true, 'partial');
  for (const text of [
    t('ru', 'gitlab.settings'),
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
  assert.ok(!controls(false, 'idle').includes(t('ru', 'gitlab.run')));
  assert.ok(controls(false, 'idle').includes(t('ru', 'gitlab.settings')));
  assert.ok(!controls(true, 'idle', '', false).includes(t('ru', 'gitlab.run')));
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

test('GitLab oversized edits are blocked before acceptance', () => {
  const max = requirement.fields.text.maxLength;
  const html = renderToStaticMarkup(
    <DecisionForm
      projectId="demo"
      locale="en"
      reviewId={review.id}
      proposal={{ ...review.proposals[0], text: 'x'.repeat(max + 1) }}
      decision="accept"
      onCancel={() => {}}
    />,
  );
  assert.ok(html.includes(t('en', 'validation.maxLength', { max })));
  assert.match(html, /<button[^>]*type="submit"[^>]*disabled/);
  const link = renderToStaticMarkup(
    <DecisionForm
      projectId="demo"
      locale="en"
      reviewId={review.id}
      proposal={review.proposals[0]}
      decision="link"
      onCancel={() => {}}
    />,
  );
  assert.ok(link.includes('value="rule+one"'));
});

test('GitLab review actions follow server grants and administrator status independently', () => {
  const viewOnly = render({ ...review, canDecide: false });
  assert.doesNotMatch(viewOnly, /<textarea|<button|<input/);
  assert.ok(viewOnly.includes('Send by email only.'));
  const member = render();
  assert.ok(member.includes(t('en', 'gitlab.accept')));
  assert.ok(!member.includes(t('en', 'gitlab.comment.prepare')));
  assert.ok(render(review, true).includes(t('en', 'gitlab.comment.prepare')));
  const sent = render({ ...review, commentUrl: `${url}#note_19`, commentText: 'Clarify?' }, true);
  assert.ok(sent.includes(t('en', 'gitlab.comment.update')));
  assert.ok(sent.includes(`href="${url}#note_19"`));
  for (const verdict of ['compatible', 'insufficient', 'no_baseline']) {
    assert.ok(
      !render({ ...review, verdict, conflicts: [] }, true).includes(
        t('en', 'gitlab.comment.prepare'),
      ),
    );
  }
});

test('GitLab source controls display real bindings and hide member management', () => {
  const settings = (admin: boolean, users: string[]) =>
    renderToStaticMarkup(
      <SourceSettings projectId="demo" locale="en" data={{ ...summary, users, admin }} />,
    );
  const html = settings(true, ['Alex']);
  for (const text of [
    '123',
    'epic:15:3',
    'team/app',
    'Returns',
    t('en', 'gitlab.access'),
    t('en', 'gitlab.add'),
  ])
    assert.ok(html.includes(text), text);
  assert.ok(!settings(true, []).includes(t('en', 'gitlab.access')));
  assert.doesNotMatch(settings(false, []), /<button|<select|<input/);
});

test('GitLab comment drafts are local, editable and exclude private analysis', () => {
  for (const locale of ['ru', 'en'] as const) {
    const html = renderToStaticMarkup(
      <CommentEditor
        projectId="demo"
        locale={locale}
        review={review}
        canPublish={false}
        onClose={() => {}}
      />,
    );
    assert.match(html, /<textarea/);
    assert.ok(html.includes(t(locale, 'gitlab.comment.preview')));
    assert.ok(html.includes(t(locale, 'gitlab.comment.unavailable')));
    assert.ok(!html.includes(t(locale, 'gitlab.comment.send')));
    assert.doesNotMatch(html, /Send by SMS|R-9|rule\+one|channels differ|Which channel/);
  }
  const editing = renderToStaticMarkup(
    <CommentEditor
      projectId="demo"
      locale="en"
      review={{ ...review, commentUrl: `${url}#note_9`, commentText: 'Already sent' }}
      canPublish
      onClose={() => {}}
    />,
  );
  assert.match(editing, /<textarea[^>]*>Already sent<\/textarea>/);
});

test('GitLab source changes require project administration and connecting new sources requires system access', () => {
  const controls = (role: string, systemAdmin = false, archived = false) =>
    renderToStaticMarkup(
      <AccessContext.Provider
        value={{
          access: {
            gateway: true,
            systemAdmin,
            canCreateProjects: false,
            login: 'alice',
            revision: '1',
          },
          project: { id: 'demo', name: 'Demo', role, archived },
        }}
      >
        <SourceSettings projectId="demo" locale="en" data={summary} />
      </AccessContext.Provider>,
    );
  for (const html of [controls('viewer'), controls('editor'), controls('admin', true, true)]) {
    assert.doesNotMatch(html, /<button|<input|<select|<form/);
  }
  assert.ok(controls('admin').includes(t('en', 'gitlab.test')));
  assert.ok(!controls('admin').includes(t('en', 'gitlab.add')));
  assert.ok(controls('admin', true).includes(t('en', 'gitlab.add')));
});

test('the GitLab comment suggests only a direct plain-text issue quote, never a discussion or Markdown command', () => {
  function draft(quote: string, sourceUrl = url) {
    const conflict = { ...review.conflicts[0], quote, url: sourceUrl };
    const html = renderToStaticMarkup(
      <CommentEditor
        projectId="demo"
        locale="en"
        review={{ ...review, conflicts: [conflict] }}
        canPublish
        onClose={() => {}}
      />,
    );
    return html.match(/<textarea[^>]*>(.*)<\/textarea>/s)?.[1] ?? '';
  }
  assert.match(draft('Allow guests to check out'), /Allow guests to check out/);
  assert.doesNotMatch(draft('Discussion note', `${url}#note_48`), /Discussion note/);
  for (const unsafe of [
    '\n/close',
    '@all',
    '[link](https://elsewhere.test)',
    '![image](https://elsewhere.test)',
  ])
    assert.ok(!draft(unsafe).includes(unsafe));
});

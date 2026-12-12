import assert from 'node:assert/strict';
import test from 'node:test';
import { renderToStaticMarkup } from 'react-dom/server';
import { DecisionCard } from '../app/projects/[id]/classification/ClassificationCard.tsx';
import { t } from '../lib/i18n.ts';

function renderDecision(statusInHeader: boolean) {
  return renderToStaticMarkup(
    <DecisionCard
      projectId="p"
      locale="ru"
      original="Original requirement"
      version={4}
      showText={false}
      statusInHeader={statusInHeader}
      configured={false}
      suggestionRevision={0}
      entry={{
        __typename: 'RequirementClassification',
        projectId: 'p',
        requirementId: 'r',
        textVersion: 3,
        revision: 2,
        status: 'confirmed',
        semanticType: 'business_rule',
        representationType: 'statement',
        source: 'user',
        digest: '',
        profile: '',
        questionVersion: '',
        errorCode: '',
        reason: '',
        rulesVersion: '',
        model: '',
        createdAt: '',
        alternatives: [],
      }}
    />,
  );
}

test('requirement classification shows the classified text version instead of repeating the header status', () => {
  const html = renderDecision(true);
  assert.ok(html.includes(`<dt>${t('ru', 'requirements.metaVersion')}</dt><dd>3</dd>`));
  assert.ok(!html.includes(t('ru', 'review.status')));
  assert.ok(!html.includes(t('ru', 'classification.confirmed')));
  for (const key of [
    'classification.business_rule',
    'classification.statement',
    'review.manualSource',
    'review.history',
  ]) {
    assert.ok(html.includes(t('ru', key)), key);
  }
  assert.ok(html.includes(t('ru', 'review.stale', { previous: 3, current: 4 })));
  assert.ok(html.includes(`${t('ru', 'requirements.edit')}</button>`));
  assert.ok(html.includes(t('ru', 'review.edit')));
});

test('classification without a status in the header keeps status and full source in the body', () => {
  const html = renderDecision(false);
  assert.ok(
    html.includes(
      `<dt>${t('ru', 'review.status')}</dt><dd>${t('ru', 'classification.confirmed')}</dd>`,
    ),
  );
  assert.ok(html.includes(t('ru', 'review.manual')));
  assert.ok(html.includes(`${t('ru', 'review.edit')}</button>`));
});

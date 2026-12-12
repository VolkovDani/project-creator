import assert from 'node:assert/strict';
import test from 'node:test';
import { renderToStaticMarkup } from 'react-dom/server';
import { AccessContext } from '../app/components/Access.tsx';
import CandidateDefinition from '../app/projects/[id]/CandidateDefinition.tsx';
import { GlossaryDetails } from '../app/projects/[id]/glossary/GlossaryDetails.tsx';
import { RequirementIndexAction } from '../app/projects/[id]/RagTools.tsx';
import { TestCaseAssistant } from '../app/projects/[id]/test-cases/TestCaseAssistant.tsx';
import { t } from '../lib/i18n.ts';

function controls(role: string, archived = false) {
  const access = {
    login: 'alex',
    gateway: true,
    systemAdmin: false,
    canCreateProjects: false,
    revision: '2',
  };
  const project = { id: 'p', name: 'Demo', role, archived };
  const term = {
    id: 't',
    name: 'Term',
    definition: 'Definition text',
    context: '',
    variants: [],
    version: 1,
    sourceId: 'r',
    sourceVersion: 1,
    createdAt: '',
    updatedAt: '',
  };
  const candidate = {
    name: 'Test',
    abbreviation: 'T',
    sourceId: 'r',
    sourceVersion: 1,
    before: '',
    after: '',
    beforeTruncated: false,
    afterTruncated: false,
    start: 0,
    end: 1,
  };
  return renderToStaticMarkup(
    <AccessContext.Provider value={{ access, project }}>
      <GlossaryDetails
        projectId="p"
        locale="en"
        term={term}
        narrow={false}
        onClose={() => {}}
        onDeleted={() => {}}
      />
      <CandidateDefinition
        projectId="p"
        locale="en"
        candidate={candidate}
        name="Test"
        onApply={() => {}}
      />
      <TestCaseAssistant projectId="p" locale="en" caseId="c" citationHref={() => '#'} />
      <RequirementIndexAction locale="en" requirementId="r" version={1} index={async () => {}} />
    </AccessContext.Provider>,
  );
}

test('viewers and archived projects retain glossary reading without edit or AI controls', () => {
  for (const html of [controls('viewer'), controls('admin', true)]) {
    assert.match(html, /Definition text/);
    assert.ok(html.includes(t('en', 'glossary.mentions')));
    for (const key of [
      'glossary.edit',
      'requirements.delete',
      'glossary.generateDefinition',
      'testAssistant.review',
      'rag.index',
    ]) {
      assert.ok(!html.includes(`>${t('en', key)}<`), key);
    }
  }
});
test('editors can draft and review content, only project admins can index', () => {
  const html = controls('editor');
  for (const key of ['glossary.edit', 'glossary.generateDefinition', 'testAssistant.review']) {
    assert.ok(html.includes(t('en', key)), key);
  }
  assert.ok(!html.includes(`>${t('en', 'rag.index')}<`));
  assert.ok(controls('admin').includes(`>${t('en', 'rag.index')}<`));
});

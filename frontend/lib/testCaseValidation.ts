import contract from '../../contracts/test-case.json' with { type: 'json' };
import type { SaveProjectTestCaseMutation, SaveTestCaseInput } from './generated';

export type TestCaseError = SaveProjectTestCaseMutation['saveTestCase']['fieldErrors'][number];
export const testCaseLimits = contract.limits;
export const caseTextFields = ['title', 'productRole', 'initialState', 'preconditions'] as const;

export function checkCaseText(field: keyof typeof contract.fields, value: string) {
  const normalized = value.replace(/^[ \t\r\n]+|[ \t\r\n]+$/g, '');
  const { required, maxLength } = contract.fields[field];
  if (!normalized.isWellFormed() || normalized.includes('\0'))
    return { normalized, code: 'INVALID_ENCODING', messageKey: 'validation.invalidEncoding' };
  if (required && !normalized)
    return { normalized, code: 'REQUIRED', messageKey: 'validation.required' };
  if (Array.from(normalized).length > maxLength)
    return { normalized, code: 'MAX_LENGTH', messageKey: 'validation.maxLength', maxLength };
  return { normalized };
}

export function validateTestCase(input: SaveTestCaseInput) {
  const errors: TestCaseError[] = [];
  function add(path: string[], code: string, messageKey: string, max?: number) {
    errors.push({
      path: ['input', ...path],
      code,
      messageKey,
      params: max === undefined ? [] : [{ key: 'max', value: max }],
    });
  }
  function checkText(field: keyof typeof contract.fields, value: string, path: string[]) {
    const result = checkCaseText(field, value);
    if (result.code) add(path, result.code, result.messageKey, result.maxLength);
  }
  function checkLength(field: keyof typeof contract.limits, length: number, path: string[]) {
    if (length > contract.limits[field])
      add(path, 'MAX_ITEMS', 'testCases.maxItems', contract.limits[field]);
    else if (length === 0 && (field === 'steps' || field === 'passCriteria'))
      add(path, 'REQUIRED', 'validation.required');
  }
  for (const field of caseTextFields) checkText(field, input[field], [field]);
  checkLength('steps', input.steps.length, ['steps']);
  input.steps.forEach((step, index) => {
    const path = ['steps', String(index)];
    checkText('action', step.action, [...path, 'action']);
    checkText('expectedOutcome', step.expectedOutcome, [...path, 'expectedOutcome']);
    checkLength('evidence', step.evidence.length, [...path, 'evidence']);
  });
  checkLength('passCriteria', input.passCriteria.length, ['passCriteria']);
  input.passCriteria.forEach(({ text }, index) => {
    checkText('criterion', text, ['passCriteria', String(index), 'text']);
  });
  checkLength('coverage', input.coverage.length, ['coverage']);
  return errors;
}

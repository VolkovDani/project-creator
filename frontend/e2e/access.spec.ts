import { expect, type Page } from '@playwright/test';
import type { ProjectRoleChangeInput } from '../lib/generated';
import { mockBackend, test } from './backend';

function fixture({
  role = 'viewer',
  systemAdmin = false,
}: {
  role?: string;
  systemAdmin?: boolean;
} = {}) {
  const currentAccess = {
    login: 'alex.smith',
    gateway: true,
    systemAdmin,
    canCreateProjects: false,
    revision: '4',
  };
  const project = {
    id: 'p',
    role,
    archived: false,
    name: 'Project Alpha',
    goal: 'Alpha goal',
    description: 'Original text',
  };
  const writes: ProjectRoleChangeInput[][] = [];
  const members = [{ login: 'bob', role: 'admin' }];
  const pageInfo = { hasNextPage: false, endCursor: null };
  let left = false;
  const grants = new Set<string>();
  mockBackend(({ payload, fulfill }) => {
    const reply = (data: unknown) => fulfill({ json: { data } });
    switch (payload.operationName) {
      case 'CurrentAccess':
        return reply({ currentAccess });
      case 'ProjectConnection': {
        const visible = !!role && !left && project.archived === !!payload.variables.archived;
        return reply({
          currentAccess,
          projectsConnection: {
            edges: visible ? [{ cursor: 'p', node: project }] : [],
            totalCount: visible ? 1 : 0,
            pageInfo,
          },
        });
      }
      case 'ProjectDetail':
        return reply({
          currentAccess,
          project: role && !left ? project : null,
          analysisDefaultThreshold: 0.6,
        });
      case 'SetProjectCreation': {
        const { login, allowed, revision } = payload.variables;
        if (revision !== currentAccess.revision)
          return reply({ setProjectCreation: { status: 'stale' } });
        if (allowed) grants.add(login);
        else grants.delete(login);
        currentAccess.revision = String(Number(currentAccess.revision) + 1);
        return reply({ setProjectCreation: { status: 'ok' } });
      }
      case 'UpdateProject':
        Object.assign(project, payload.variables.input);
        return fulfill({
          json: {
            data: { updateProject: { project: { id: project.id }, fieldErrors: [] } },
            extensions: { cacheTags: ['projects'] },
          },
        });
      case 'AccessMatrix':
        return reply({
          accessMatrix: {
            revision: currentAccess.revision,
            systemAdmins: ['root'],
            users: ['amy', 'bob'].map((login) => ({ login, canCreateProjects: grants.has(login) })),
            projects: [
              { projectId: 'p', name: project.name, archived: project.archived, members },
              ...(!payload.variables.projectId
                ? [{ projectId: 'b', name: 'Project Beta', archived: true, members: [] }]
                : []),
            ],
          },
        });
      case 'ChangeProjectRoles': {
        writes.push([payload.variables.changes].flat());
        currentAccess.revision = String(Number(currentAccess.revision) + 1);
        return reply({ changeProjectRoles: { status: 'ok' } });
      }
      case 'AccessAudit':
        return reply({
          accessAudit: {
            items: [
              {
                id: '4',
                projectId: 'p',
                projectName: project.name,
                actor: 'bob',
                login: 'amy',
                action: 'role',
                previousValue: '',
                newValue: 'editor',
                createdAt: '2026-01-02T03:04:05Z',
              },
            ],
            pageInfo,
          },
        });
      case 'LeaveProject':
        left = true;
        return reply({ leaveProject: { status: 'ok' } });
      case 'ProjectArchivePreview':
        return reply({
          projectArchivePreview: {
            projectId: 'p',
            archived: project.archived,
            active: 2,
            pending: 3,
          },
        });
      case 'ArchiveProject':
      case 'RestoreProject': {
        project.archived = payload.operationName === 'ArchiveProject';
        return reply({
          [project.archived ? 'archiveProject' : 'restoreProject']: {
            projectId: 'p',
            archived: project.archived,
            active: 2,
            pending: 3,
          },
        });
      }
      default:
        throw Error(`Unexpected ${payload.operationName}`);
    }
  });
  return { writes, left: () => left, grants, currentAccess };
}
async function openMenu(page: Page) {
  const trigger = page.getByRole('button', { name: 'User menu for alex.smith' });
  await trigger.click();
  const profile = page.getByRole('region', { name: 'Profile and settings' });
  await expect(profile).toBeVisible();
  const bounds = await profile.boundingBox();
  expect(bounds?.x).toBeGreaterThanOrEqual(0);
  return profile;
}
test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('project-creator-locale', 'en'));
});
test('gateway landing offers login copy and omits inaccessible actions', async ({
  page,
  context,
}) => {
  fixture({ role: '' });
  await context.grantPermissions(['clipboard-write', 'clipboard-read']);
  await page.goto('/');
  await expect(page.getByRole('link', { name: 'Create project' })).toHaveCount(0);
  await page.getByRole('button', { name: 'Copy login' }).click();
  await expect(page.getByText('Login copied')).toBeVisible();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe('alex.smith');
  const profile = await openMenu(page);
  await expect(profile.getByText('Project role')).toHaveCount(0);
  await expect(profile.getByRole('link')).toHaveCount(0);
  await page.keyboard.press('Escape');
  await expect(profile).toBeHidden();
  await page.goto('/projects/p');
  await expect(page.getByText('Project not found or you do not have access.')).toBeVisible();
  await expect(page.getByText('Alpha goal')).toHaveCount(0);
});
test('gateway profile shows the active role and leave requires confirmation', async ({ page }) => {
  const backend = fixture({ role: 'editor' });
  await page.goto('/');
  await expect(page.locator('article').getByText('Editor')).toBeVisible();
  await page.getByRole('link', { name: 'Project Alpha', exact: true }).click();
  await expect(page.getByRole('button', { name: 'Edit project' })).toHaveCount(0);
  const profile = await openMenu(page);
  await expect(profile.getByText('Editor')).toBeVisible();
  await expect(profile.getByText('Not allowed')).toBeVisible();
  await profile.getByRole('button', { name: 'Leave project' }).click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByRole('button', { name: 'Cancel' })).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  expect(backend.left()).toBe(false);
  await (await openMenu(page)).getByRole('button', { name: 'Leave project' }).click();
  await dialog.getByRole('button', { name: 'Leave project' }).click();
  await expect(page.getByRole('button', { name: 'Copy login' })).toBeVisible();
});
for (const wizard of [false, true]) {
  test(`gateway ${wizard ? 'bulk wizard' : 'matrix'} submits one corrected selection`, async ({
    page,
  }) => {
    const { writes } = fixture({ systemAdmin: true });
    await page.goto('/');
    const profile = await openMenu(page);
    await expect(profile.getByText('System administrator')).toBeVisible();
    await profile.getByRole('link', { name: 'Administration' }).click();
    await page.getByRole('link', { name: wizard ? /Bulk role changes/ : /Access matrix/ }).click();
    const button = page.getByRole('button', { name: 'Review changes' });
    if (wizard) {
      await page.getByLabel('amy', { exact: true }).check();
      await page.getByLabel('bob', { exact: true }).check();
      await page.getByLabel('Project Alpha', { exact: true }).check();
    } else {
      await page.getByLabel('Without project administrators').check();
      await expect(page.getByRole('columnheader', { name: 'Project Alpha' })).toHaveCount(0);
      await page.getByLabel('Without project administrators').uncheck();
      await page.getByLabel('amy · Project Alpha', { exact: true }).selectOption('viewer');
      await page.getByLabel('bob · Project Alpha', { exact: true }).selectOption('viewer');
    }
    await button.click();
    await expect(page.getByLabel('Apply · bob · Project Alpha')).not.toBeChecked();
    const amy = page.getByLabel('Apply · amy · Project Alpha');
    await amy.uncheck();
    await expect(page.getByRole('button', { name: 'Save changes (0)' })).toBeDisabled();
    await page.getByLabel('amy · Project Alpha', { exact: true }).selectOption('editor');
    await amy.check();
    await page.getByRole('button', { name: 'Save changes (1)' }).click();
    await expect(page.getByText('Changes saved')).toBeVisible();
    expect(writes).toEqual([[{ login: 'amy', projectId: 'p', previousRole: '', role: 'editor' }]]);
  });
}
test('gateway project administrators can still manage members and audit after archiving', async ({
  page,
}) => {
  fixture({ role: 'admin' });
  await page.goto('/projects/p');
  await page.getByRole('button', { name: 'Archive project' }).click();
  const dialog = page.getByRole('dialog');
  await expect(dialog).toContainText('Pending 3 · Running 2');
  await dialog.getByRole('button', { name: 'Archive project' }).click();
  await expect(page.getByRole('button', { name: 'Restore project' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Edit project' })).toHaveCount(0);
  await page.goto('/projects/p/technical');
  await expect(page.locator('main a[href$="/token-limits"]')).toHaveCount(0);
  await page.locator('main a[href$="/administration"]').click();
  await expect(page.getByRole('link', { name: /Access matrix/ })).toHaveCount(0);
  await page.getByRole('link', { name: /Project members/ }).click();
  await expect(page.getByRole('combobox', { name: /amy · Project Alpha/ })).toBeEnabled();
  await page.locator('main a[href$="/administration"]').click();
  await page.getByRole('link', { name: /Project audit log/ }).click();
  await expect(page.getByText('Role changed')).toBeVisible();
  await page.goto('/');
  await page.getByRole('button', { name: 'Archive', exact: true }).click();
  await page.getByRole('link', { name: 'Project Alpha', exact: true }).click();
  await page.getByRole('button', { name: 'Restore project' }).click();
  await dialog.getByRole('button', { name: 'Restore project' }).click();
  await expect(page.getByRole('button', { name: 'Edit project' })).toBeVisible();
});
test('gateway project edits refresh the overview without a live event', async ({ page }) => {
  fixture({ role: 'admin' });
  await page.goto('/projects/p');
  await page.getByRole('button', { name: 'Edit project' }).click();
  const form = page.locator('form');
  await form.getByLabel('Name').fill('Revised name');
  await form.getByLabel('Goal').fill('Revised goal');
  await form.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Revised name', level: 1 })).toBeVisible();
  await expect(page.getByText('Revised goal', { exact: true })).toBeVisible();
});
test('gateway creation grants require a current directory revision and update only the selected account', async ({
  page,
}) => {
  const { grants, currentAccess } = fixture({ systemAdmin: true });
  await page.goto('/administration/users');
  const amy = page.getByRole('row', { name: /amy/ });
  const grant = amy.getByRole('button', { name: 'Allow creation' });
  await expect(grant).toBeVisible();
  currentAccess.revision = '9';
  await grant.click();
  await expect(page.getByText(/Access changed/)).toBeVisible();
  expect(grants.size).toBe(0);
  await grant.click();
  const revoke = amy.getByRole('button', { name: 'Revoke permission' });
  await expect(revoke).toBeVisible();
  expect([...grants]).toEqual(['amy']);
  await revoke.click();
  await expect(grant).toBeVisible();
  expect(grants.size).toBe(0);
});

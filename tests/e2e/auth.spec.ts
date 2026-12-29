import { expect, test } from '@playwright/test';

const ADMIN_EMAIL = process.env.SEED_ADMIN_EMAIL || 'admin@traccar-go.local';
const ADMIN_PASSWORD = process.env.SEED_ADMIN_PASSWORD || 'ChangeMeLocally123!';

test('auth flow: redirect, login, token reveal once, and revoke', async ({ page }) => {
    const consoleErrors: string[] = [];
    page.on('console', (msg) => {
        if (msg.type() === 'error') {
            consoleErrors.push(msg.text());
        }
    });

    await page.goto('/admin/users');
    await expect(page).toHaveURL(/\/login/);

    await page.fill('#email', ADMIN_EMAIL);
    await page.fill('#password', 'WrongPassword123!');
    await page.getByTestId('login-submit').click();
    await expect(page.getByTestId('login-error')).toBeVisible();

    await page.fill('#password', ADMIN_PASSWORD);
    await page.getByTestId('login-submit').click();
    await expect(page.getByTestId('current-user')).toBeVisible();
    await expect(page.getByTestId('admin-nav')).toBeVisible();

    await page.goto('/settings/tokens');
    await page.getByTestId('create-token-open').click();
    await page.fill('#token-name', 'E2E Token');
    await page.getByTestId('create-token-submit').click();

    const plaintextEl = page.getByTestId('new-token-plaintext');
    await expect(plaintextEl).toBeVisible();
    const secret = (await plaintextEl.textContent())?.trim() || '';
    expect(secret.startsWith('trc_live_')).toBe(true);

    await page.getByRole('button', { name: 'Done' }).click();
    await page.reload();
    await expect(page.getByText(secret)).toHaveCount(0);
    await expect(page.getByText('E2E Token')).toBeVisible();

    await page.getByRole('button', { name: 'Revoke' }).first().click();
    await expect(page.getByText('Revoked')).toBeVisible();
    expect(consoleErrors).toEqual([]);
});

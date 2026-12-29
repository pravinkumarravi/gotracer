import { expect, test } from '@playwright/test';

test('alerts page redirects unauthenticated visitors to login', async ({ page }) => {
    await page.goto('/alerts');
    await expect(page).toHaveURL(/\/login/);
});

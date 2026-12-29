import { expect, test } from '@playwright/test';

test('live map page redirects unauthenticated visitors to login', async ({ page }) => {
    await page.goto('/map');
    await expect(page).toHaveURL(/\/login/);
});

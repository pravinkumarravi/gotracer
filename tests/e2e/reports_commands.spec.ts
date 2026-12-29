import { expect, test } from '@playwright/test';

test('reports and commands pages redirect unauthenticated visitors to login', async ({ page }) => {
    await page.goto('/reports');
    await expect(page).toHaveURL(/\/login/);
    await page.goto('/commands');
    await expect(page).toHaveURL(/\/login/);
});

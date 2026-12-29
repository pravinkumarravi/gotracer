import { expect, test } from '@playwright/test';

test('app loads cleanly and reports healthy dependencies', async ({ page }) => {
    const consoleErrors: string[] = [];
    page.on('console', (msg) => {
        if (msg.type() === 'error') {
            consoleErrors.push(msg.text());
        }
    });

    await page.goto('/');
    await expect(page.getByRole('heading', { name: 'Traccar Go' })).toBeVisible();
    await expect(page.getByTestId('health-status')).toContainText(/ok/i);
    expect(consoleErrors).toEqual([]);
});

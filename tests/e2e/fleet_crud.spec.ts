import { expect, test } from '@playwright/test';

const ADMIN_EMAIL = process.env.SEED_ADMIN_EMAIL || 'admin@traccar-go.local';
const ADMIN_PASSWORD = process.env.SEED_ADMIN_PASSWORD || 'ChangeMeLocally123!';

test('fleet CRUD flow: devices, geofences, and drivers', async ({ page }) => {
    const consoleErrors: string[] = [];
    page.on('console', (msg) => {
        if (msg.type() === 'error') {
            consoleErrors.push(msg.text());
        }
    });

    await page.goto('/login');
    await page.fill('#email', ADMIN_EMAIL);
    await page.fill('#password', ADMIN_PASSWORD);
    await page.getByTestId('login-submit').click();
    await expect(page.getByTestId('current-user')).toBeVisible();

    const uniqueImei = `8699${Date.now().toString().slice(-11)}`;
    await page.goto('/devices');
    await page.getByTestId('create-device-open').click();
    await page.fill('#device-name', 'E2E Truck');
    await page.fill('#device-unique-id', uniqueImei);
    await page.getByTestId('create-device-submit').click();
    await expect(page.getByText('E2E Truck')).toBeVisible();

    // Duplicate IMEI shows clean inline error.
    await page.getByTestId('create-device-open').click();
    await page.fill('#device-name', 'Dup Truck');
    await page.fill('#device-unique-id', uniqueImei);
    await page.getByTestId('create-device-submit').click();
    await expect(page.getByTestId('device-form-error')).toBeVisible();
    await page.keyboard.press('Escape');

    await page.goto('/geofences');
    await page.getByTestId('create-geofence-open').click();
    await page.fill('#gf-name', `E2E Zone ${Date.now()}`);
    await page.getByTestId('create-geofence-submit').click();
    await expect(page.getByText(/E2E Zone/)).toBeVisible();

    await page.goto('/drivers');
    await page.getByTestId('create-driver-open').click();
    await page.fill('#driver-name', 'E2E Driver');
    await page.fill('#driver-uid', `RFID-${Date.now()}`);
    await page.getByRole('button', { name: 'Create' }).click();
    await expect(page.getByText('E2E Driver')).toBeVisible();

    const unexpectedErrors = consoleErrors.filter((msg) => !msg.includes('409 (Conflict)'));
    expect(unexpectedErrors).toEqual([]);
});

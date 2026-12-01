import { test, expect } from '@playwright/test';

// Smoke tests that need no backend: routing guards and the public pages.

test('unauthenticated visitors are sent to sign in', async ({ page }) => {
    await page.goto('/strategic');
    await expect(page).toHaveURL(/\/login/);
    await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible();
});

test('sign-in form requires both fields', async ({ page }) => {
    await page.goto('/login');
    const submit = page.getByRole('button', { name: 'Sign in' });
    await expect(submit).toBeDisabled();
    await page.getByLabel('Phone number').fill('+2348000000100');
    await page.getByLabel('Password', { exact: true }).fill('x');
    await expect(submit).toBeEnabled();
});

test('request access is reachable from sign in', async ({ page }) => {
    await page.goto('/login');
    await page.getByRole('link', { name: 'Request access' }).click();
    await expect(page.getByRole('heading', { name: 'Request access' })).toBeVisible();
    await expect(page.getByRole('radio', { name: /Agency officer/ })).toBeChecked();
});

test('pages carry the authorised-use banner', async ({ page }) => {
    await page.goto('/login');
    // The notice appears in the page banner and beside the form.
    await expect(page.getByText(/Authorised use only/i).first()).toBeVisible();
});

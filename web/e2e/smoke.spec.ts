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

test("a deployment in another country shows that country's map and details", async ({ page }) => {
    // The API may be on another origin (NEXT_PUBLIC_API_URL), so answer as a
    // cross-origin API would.
    await page.route('**/api/v1/deployment', (route) => {
        const cors = {
            'Access-Control-Allow-Origin': route.request().headers()['origin'] || '*',
            'Access-Control-Allow-Credentials': 'true',
            'Access-Control-Allow-Headers': 'content-type',
        };
        if (route.request().method() === 'OPTIONS') return route.fulfill({ status: 204, headers: cors });
        return route.fulfill({
            headers: cors,
            json: {
                country: { iso2: 'GH', iso3: 'GHA', name: 'Ghana' },
                map: { center: [-1.03, 7.72], bounds: [-3.24, 4.76, 1.19, 11.17] },
                outline: { type: 'Polygon', coordinates: [[[-3.24, 5.1], [1.19, 6.1], [0.6, 11.1], [-2.8, 11.0], [-3.24, 5.1]]] },
                outline_source: 'test',
                neighbours: [{ iso2: 'TG', name: 'Togo', outline: { type: 'Polygon', coordinates: [[[1.19, 6.1], [1.8, 6.1], [1.8, 11.0], [0.6, 11.1], [1.19, 6.1]]] } }],
                labels: { level1: 'Region', level1_plural: 'Regions', level2: 'District', level2_plural: 'Districts' },
                areas: { level1: 16, level2: 260, sources: ['geoboundaries'] },
                language: 'en',
                tenant: 'gh',
                timezone: 'Africa/Accra',
                calling_code: 233,
            },
        });
    });
    await page.goto('/login');
    await expect(page.getByRole('img', { name: 'Map of Ghana with reported incidents' })).toBeVisible({ timeout: 20_000 });
    await expect(page.getByText('Situation room · Ghana').first()).toBeVisible();
    // Its neighbours are drawn and named around it.
    await expect(page.locator('svg [data-neighbour="TG"]')).toHaveCount(1);
    await expect(page.locator('svg text', { hasText: 'Togo' })).toBeVisible();
    await expect(page.getByLabel('Phone number')).toHaveAttribute('placeholder', '+233 …');
});

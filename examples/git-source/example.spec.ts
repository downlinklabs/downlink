import { test, expect } from "@playwright/test";

test("example.com serves its landing page", async ({ page }) => {
  await page.goto("https://example.com");
  await expect(page).toHaveTitle(/Example Domain/);
});

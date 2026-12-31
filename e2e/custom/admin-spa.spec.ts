import { test, expect } from "@playwright/test";

test.describe("HydroGo Admin SPA", () => {
  // The suite shares a signed-in session (HYDRO_E2E_STORAGE_STATE); these
  // journeys start at the sign-in page, so they begin without it.
  test.use({ storageState: { cookies: [], origins: [] } });

  test("loads admin shell and redirects unauthenticated visitor to login", async ({ page }) => {
    await page.goto("/admin");
    // Should show the SPA title and login form
    await expect(page).toHaveTitle(/HydroGo/i);
    await expect(page.locator('input[type="email"], input[name="email"]')).toBeVisible();
    await expect(page.locator('input[type="password"], input[name="password"]')).toBeVisible();
  });

  test("can authenticate and navigate dashboard modules", async ({ page }) => {
    const email = process.env.HYDRO_ADMIN_EMAIL || process.env.HYDRO_E2E_ADMIN_EMAIL;
    const password = process.env.HYDRO_ADMIN_PASSWORD || process.env.HYDRO_E2E_ADMIN_PASSWORD;

    // testguard:allow-skip optional live-credential spec
    test.skip(!email || !password, "Admin credentials required for authenticated journey");

    await page.goto("/admin/#/login");
    await page.locator('input[type="email"], input[name="email"]').fill(email!);
    await page.locator('input[type="password"], input[name="password"]').fill(password!);
    await page.locator('button[type="submit"]').click();

    // Verify successful dashboard landing
    await expect(page.locator("aside")).toBeVisible();
    // "Dashboard" is both the sidebar entry and the page heading.
    await expect(page.locator("aside").getByText("Dashboard")).toBeVisible();

    const pageErrors: string[] = [];
    const serverErrors: string[] = [];
    page.on("pageerror", (err) => pageErrors.push(err.message));
    page.on("response", (res) => {
      if (res.status() >= 500) serverErrors.push(`${res.status()} ${res.url()}`);
    });

    // Verify notification bell popover opens cleanly on live admin server.
    const notifBtn = page.getByRole("button", { name: "Notifications" });
    if (await notifBtn.count()) {
      await notifBtn.first().click();
      await expect(page.getByText(/Notifications|No new notifications/i).first()).toBeVisible();
      await page.keyboard.press("Escape");
    }

    // Navigate via sidebar/SPA link to AI Access screen and ensure clean render.
    const aiLink = page.locator("aside").locator('a[href="/admin/ai-access"]');
    if (await aiLink.count()) {
      await aiLink.click();
      await expect(page.getByRole("main")).toBeVisible();
    }

    expect(pageErrors).toEqual([]);
    expect(serverErrors).toEqual([]);
  });
});

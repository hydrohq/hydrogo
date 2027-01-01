import { expect, test } from "@playwright/test";
import { ADMIN_EMAIL, ADMIN_PASSWORD } from "./global-setup";

const hydro = (path = "") => `${process.env.JOURNEY_HYDRO_URL}${path}`;

test("core admin module routes render without console/page errors", async ({ page }) => {
  const pageErrors: string[] = [];
  const consoleErrors: string[] = [];
  page.on("pageerror", (err) => pageErrors.push(err.message));
  page.on("console", (msg) => {
    if (msg.type() === "error") consoleErrors.push(msg.text());
  });

  await page.goto(hydro("/admin/login"));
  await page.locator('input[type="email"]').fill(ADMIN_EMAIL);
  await page.locator('input[type="password"]').fill(ADMIN_PASSWORD);
  await Promise.all([
    page.waitForURL((u) => !u.pathname.includes("/login")),
    page.locator('button[type="submit"]').first().click(),
  ]);

  const routes = [
    "/admin/dashboard",
    "/admin/pages",
    "/admin/news",
    "/admin/media",
    "/admin/site",
    "/admin/system",
    "/admin/users",
    "/admin/roles",
    "/admin/workflows",
  ];

  for (const route of routes) {
    await page.goto(hydro(route), { waitUntil: "domcontentloaded" });
    await expect(page.locator("body")).not.toBeEmpty();
    await expect(page.getByText(/something went wrong/i)).toHaveCount(0);
  }

  expect(pageErrors, `page errors: ${pageErrors.join("; ")}`).toEqual([]);
  expect(consoleErrors, `console errors: ${consoleErrors.join("; ")}`).toEqual([]);
});

import { expect, test } from "@playwright/test";
import { ADMIN_EMAIL, ADMIN_PASSWORD } from "./global-setup";

const hydro = (path = "") => `${process.env.JOURNEY_HYDRO_URL}${path}`;

test("core admin module routes render without console/page errors", async ({ page }) => {
  const pageErrors: string[] = [];
  const consoleErrors: string[] = [];
  const serverErrors: string[] = [];
  page.on("pageerror", (err) => pageErrors.push(err.message));
  page.on("response", (res) => {
    if (res.status() >= 500) serverErrors.push(`${res.status()} ${res.url()}`);
  });
  page.on("console", (msg) => {
    if (msg.type() === "error") {
      const text = msg.text();
      // Optional disabled modules / favicon may return 404 in minimal journey fixtures.
      if (!text.includes("status of 404")) consoleErrors.push(text);
    }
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
  expect(serverErrors, `server 5xx errors: ${serverErrors.join("; ")}`).toEqual([]);
  expect(consoleErrors, `console errors: ${consoleErrors.join("; ")}`).toEqual([]);
});

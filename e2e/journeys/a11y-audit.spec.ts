import { expect, test, type Page } from "@playwright/test";
import { createRequire } from "node:module";
import { ADMIN_EMAIL, ADMIN_PASSWORD } from "./global-setup";

const require = createRequire(import.meta.url);
const axePath = require.resolve("axe-core");
const hydro = (path = "") => `${process.env.JOURNEY_HYDRO_URL}${path}`;

const AUDIT_ROUTES = [
  "/admin/dashboard",
  "/admin/users",
  "/admin/settings",
  "/admin/content/companies",
];

type AxeViolation = {
  id: string;
  impact?: string | null;
  help: string;
  nodes: Array<{ target: string[] }>;
};

async function runAxe(page: Page, label: string) {
  await page.addScriptTag({ path: axePath });
  const results = await page.evaluate(async () => {
    // @ts-expect-error axe is injected by addScriptTag
    const res = await window.axe.run(document);
    return res.violations.map((v: AxeViolation) => ({
      id: v.id,
      impact: v.impact,
      help: v.help,
      nodes: v.nodes.slice(0, 3).map((n) => n.target.join(" ")),
    }));
  });

  const critical = results.filter((v: { impact?: string | null }) => v.impact === "critical");
  const serious = results.filter((v: { impact?: string | null }) => v.impact === "serious");
  if (serious.length > 0) {
    console.warn(`[a11y][serious] ${label}: ${JSON.stringify(serious)}`);
  }
  expect(critical, `critical axe-core violations on ${label}: ${JSON.stringify(critical)}`).toEqual([]);
}

async function signIn(page: Page) {
  await page.goto(hydro("/admin/login"));
  await page.locator('input[type="email"]').fill(ADMIN_EMAIL);
  await page.locator('input[type="password"]').fill(ADMIN_PASSWORD);
  await Promise.all([
    page.waitForURL((u) => !u.pathname.includes("/login")),
    page.locator('button[type="submit"]').first().click(),
  ]);
}

test.describe("Admin accessibility audit (axe-core)", () => {
  test.use({ bypassCSP: true });

  test("login screen has no critical WCAG violations", async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(hydro("/admin/login"));
    await page.waitForLoadState("networkidle");
    await runAxe(page, "/admin/login (light)");
  });

  test("core admin routes have no critical WCAG violations in light and dark modes", async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await signIn(page);

    for (const theme of ["light", "dark"] as const) {
      await page.evaluate((nextTheme) => {
        localStorage.setItem("hydrogo-theme", nextTheme);
        document.documentElement.classList.toggle("dark", nextTheme === "dark");
      }, theme);

      for (const route of AUDIT_ROUTES) {
        await page.goto(hydro(route));
        await page.waitForLoadState("networkidle");
        await page.waitForTimeout(150);
        await runAxe(page, `${route} (${theme})`);
      }
    }
  });
});

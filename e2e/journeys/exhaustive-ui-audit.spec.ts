import { expect, test, type Page } from "@playwright/test";
import { ADMIN_EMAIL, ADMIN_PASSWORD } from "./global-setup";

const hydro = (path = "") => `${process.env.JOURNEY_HYDRO_URL}${path}`;

// Routes present in the CRM preset started by journeys/global-setup.ts.
const ROUTES = [
  "/admin/dashboard",
  "/admin/users",
  "/admin/roles",
  "/admin/audit",
  "/admin/workflows",
  "/admin/settings",
  "/admin/media",
  "/admin/content/companies",
  "/admin/content/contacts",
  "/admin/content/deals",
];

const VIEWPORTS = [
  { name: "desktop", width: 1440, height: 900 },
  { name: "mobile", width: 390, height: 844 },
] as const;

const THEMES = ["light", "dark"] as const;
const LOCALES = [
  { code: "en", dir: "ltr" },
  { code: "tr", dir: "ltr" },
  { code: "ar", dir: "rtl" },
] as const;

const RAW_I18N_KEY_RE = /\b(nav|common|audit|members|workflows|dashboard|confirm)\.[a-z0-9_]+(?:\.[a-z0-9_]+)*\b/i;

async function signIn(page: Page, email: string, password: string) {
  await page.goto(hydro("/admin/login"));
  await page.locator('input[type="email"]').fill(email);
  await page.locator('input[type="password"]').fill(password);
  await Promise.all([
    page.waitForURL((u) => !u.pathname.includes("/login")),
    page.locator('button[type="submit"]').first().click(),
  ]);
}

async function applyThemeAndLocale(page: Page, theme: "light" | "dark", locale: string) {
  await page.evaluate(
    async ({ nextTheme, nextLocale }) => {
      localStorage.setItem("hydrogo-theme", nextTheme);
      localStorage.setItem("hydro.admin.locale", nextLocale);
      for (const k of Object.keys(localStorage)) {
        if (k.startsWith("hydro.admin.locale.")) {
          localStorage.setItem(k, nextLocale);
        }
      }
      const csrfMatch = document.cookie.match(/(?:^|;\s*)hydro_csrf=([^;]+)/);
      const csrf = csrfMatch ? decodeURIComponent(csrfMatch[1]) : "";
      const res = await fetch("/api/v1/admin/account/locale", {
        method: "PUT",
        headers: {
          "Content-Type": "application/json",
          ...(csrf ? { "X-CSRF-Token": csrf } : {}),
        },
        body: JSON.stringify({ locale: nextLocale }),
      });
      if (!res.ok) {
        throw new Error(`PUT /api/v1/admin/account/locale failed with ${res.status}`);
      }
    },
    { nextTheme: theme, nextLocale: locale },
  );
}

test.describe.configure({ mode: "serial" });

test.describe("exhaustive admin UI matrix (desktop/mobile, light/dark, EN/TR/AR RTL)", () => {
  let page: Page;
  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  const serverErrors: string[] = [];

  test.beforeAll(async ({ browser }) => {
    const context = await browser.newContext({ viewport: { width: 1440, height: 900 } });
    page = await context.newPage();
    page.on("console", (msg) => {
      if (msg.type() === "error") consoleErrors.push(`[${page.url()}] ${msg.text()}`);
    });
    page.on("pageerror", (err) => pageErrors.push(`[${page.url()}] ${err.message}`));
    page.on("response", (res) => {
      if (res.status() >= 500) serverErrors.push(`${res.status()} ${res.url()}`);
    });
    await signIn(page, ADMIN_EMAIL, ADMIN_PASSWORD);
  });

  test.afterAll(async () => {
    await page?.context().close();
  });

  for (const vp of VIEWPORTS) {
    for (const theme of THEMES) {
      for (const locale of LOCALES) {
        test(`${vp.name} / ${theme} / ${locale.code} (${locale.dir})`, async () => {
          consoleErrors.length = 0;
          pageErrors.length = 0;
          serverErrors.length = 0;

          await page.setViewportSize({ width: vp.width, height: vp.height });
          await applyThemeAndLocale(page, theme, locale.code);

          // Reload once to activate theme & locale across the SPA shell.
          await page.goto(hydro("/admin/dashboard"), { waitUntil: "networkidle" });
          await expect
            .poll(async () => page.evaluate(() => document.documentElement.dir || "ltr"))
            .toBe(locale.dir);

          const overflowIssues: string[] = [];
          const leakedKeys: string[] = [];

          for (const route of ROUTES) {
            await page.goto(hydro(route), { waitUntil: "networkidle" });
            const check = await page.evaluate(
              () => {
                const overflow = document.documentElement.scrollWidth - document.documentElement.clientWidth;
                const clone = document.body.cloneNode(true) as HTMLElement;
                clone.querySelectorAll("code, pre, script, style").forEach((el) => el.remove());
                const text = clone.innerText || "";
                return { overflow, text };
              },
            );
            if (check.overflow > 1) {
              overflowIssues.push(`${route}: +${check.overflow}px`);
            }
            const match = RAW_I18N_KEY_RE.exec(check.text);
            if (match) {
              leakedKeys.push(`${route}: ${match[0]}`);
            }
          }

          expect(serverErrors, `5xx responses: ${serverErrors.join("; ")}`).toEqual([]);
          expect(pageErrors, `pageerrors: ${pageErrors.join("; ")}`).toEqual([]);
          expect(consoleErrors, `console.error: ${consoleErrors.join("; ")}`).toEqual([]);
          expect(overflowIssues, `horizontal overflow: ${overflowIssues.join("; ")}`).toEqual([]);
          expect(leakedKeys, `raw i18n keys: ${leakedKeys.join("; ")}`).toEqual([]);
        });
      }
    }
  }
});

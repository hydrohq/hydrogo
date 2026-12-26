import { mkdtempSync, rmSync, writeFileSync, mkdirSync } from "node:fs";
import { randomBytes } from "node:crypto";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import type { ChildProcess } from "node:child_process";
import { expect, test, type Page } from "@playwright/test";
import { runCommand, spawnServer, stopServer } from "../custom/server-process";

const repo = resolve(process.cwd(), "..");
const ADMIN_EMAIL = "uxadmin@e2e.test";
const ADMIN_PASS = `${randomBytes(14).toString("base64url")}-Aa1!`;

function freePort(): Promise<number> {
  return new Promise((ok, fail) => {
    const server = createServer();
    server.once("error", fail);
    server.listen(0, "127.0.0.1", () => {
      const { port } = server.address() as { port: number };
      server.close(() => ok(port));
    });
  });
}

async function waitForHealth(url: string, proc: ChildProcess, getLog: () => string) {
  const deadline = Date.now() + 60_000;
  while (Date.now() < deadline) {
    if (proc.exitCode !== null) throw new Error(`server exited early:\n${getLog()}`);
    try {
      if ((await fetch(url)).ok) return;
    } catch {
      /* booting */
    }
    await new Promise((r) => setTimeout(r, 200));
  }
  throw new Error(`server not ready at ${url}:\n${getLog()}`);
}

test.describe.configure({ mode: "serial" });

test.describe("CRM/ERP spreadsheet inline edit, semantic formats, Favorites & Trash", () => {
  let work = "";
  let serverProc: ChildProcess | null = null;
  let baseURL = "";
  let page: Page;
  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  const serverErrors: string[] = [];

  test.beforeAll(async ({ browser }) => {
    work = mkdtempSync(join(tmpdir(), "hydro-spreadsheet-ux-"));
    const bin = join(work, process.platform === "win32" ? "hydro.exe" : "hydro");
    runCommand("go", ["build", "-o", bin, "./cmd/hydro"], { cwd: repo });

    const port = await freePort();
    baseURL = `http://127.0.0.1:${port}`;
    const project = join(work, "proj");
    mkdirSync(join(project, "content-types"), { recursive: true });
    mkdirSync(join(project, "media"), { recursive: true });

    writeFileSync(
      join(project, "content-types", "deals.yaml"),
      [
        "id: deals",
        "label: Deals",
        "group: CRM",
        "title_field: name",
        "fields:",
        "  - {id: name, label: Deal Name, kind: text, required: true, list: true, searchable: true}",
        "  - {id: email, label: Email, kind: text, format: email, list: true}",
        "  - {id: amount, label: Amount, kind: number, format: currency, currency: USD, decimals: 2, list: true}",
        "  - {id: rating, label: Rating, kind: number, format: rating, list: true}",
        "",
      ].join("\n"),
    );

    const configPath = join(project, "config.yaml");
    writeFileSync(
      configPath,
      [
        "profile: compact",
        "http:",
        `  address: "127.0.0.1:${port}"`,
        `  public_origin: "${baseURL}"`,
        "database:",
        "  dialect: sqlite",
        `  dsn: "${join(project, "hydro.sqlite").replace(/\\/g, "/")}"`,
        "media:",
        `  dir: "${join(project, "media").replace(/\\/g, "/")}"`,
        'content_types_dir: "content-types"',
        "modules: [core, auth, collections]",
        "security:",
        `  public_api_origins: ["${baseURL}"]`,
        "",
      ].join("\n"),
    );

    runCommand(bin, ["migrate", "--config", configPath], { cwd: project });
    runCommand(
      bin,
      ["create-admin", "--email", ADMIN_EMAIL, "--password-stdin", "--config", configPath],
      { cwd: project, input: `${ADMIN_PASS}\n` },
    );

    const logs: string[] = [];
    serverProc = spawnServer(bin, ["serve", "--config", configPath], {
      cwd: project,
      stdio: ["ignore", "pipe", "pipe"],
    });
    serverProc.stdout?.on("data", (d) => logs.push(String(d)));
    serverProc.stderr?.on("data", (d) => logs.push(String(d)));
    await waitForHealth(`${baseURL}/healthz`, serverProc, () => logs.join("").slice(-3000));

    const context = await browser.newContext({ viewport: { width: 1440, height: 900 } });
    page = await context.newPage();
    page.on("console", (msg) => {
      if (msg.type() === "error") consoleErrors.push(`[${page.url()}] ${msg.text()}`);
    });
    page.on("pageerror", (err) => pageErrors.push(`[${page.url()}] ${err.message}`));
    page.on("response", (res) => {
      if (res.status() >= 500) serverErrors.push(`${res.status()} ${res.url()}`);
    });

    await page.goto(`${baseURL}/admin/login`);
    await page.locator('input[type="email"]').fill(ADMIN_EMAIL);
    await page.locator('input[type="password"]').fill(ADMIN_PASS);
    await Promise.all([
      page.waitForURL((u) => !u.pathname.includes("/login")),
      page.locator('button[type="submit"]').first().click(),
    ]);

    // Seed two deals via authenticated CSRF POST.
    for (const deal of [
      { name: "Acme Enterprise", email: "ada@acme.example", amount: 1200, rating: 4 },
      { name: "Northstar Pilot", email: "sam@northstar.example", amount: 500, rating: 3 },
    ]) {
      await page.evaluate(async (payload) => {
        const m = document.cookie.match(/(?:^|;\s*)hydro_csrf=([^;]+)/);
        const csrf = m ? decodeURIComponent(m[1]) : "";
        const res = await fetch("/api/v1/admin/content/deals", {
          method: "POST",
          headers: { "Content-Type": "application/json", ...(csrf ? { "X-CSRF-Token": csrf } : {}) },
          body: JSON.stringify(payload),
        });
        if (!res.ok) throw new Error(`seed deal failed: ${res.status}`);
      }, deal);
    }
  });

  test.afterAll(async () => {
    await page?.context().close();
    if (serverProc) await stopServer(serverProc);
    if (work) rmSync(work, { recursive: true, force: true });
  });

  test.afterEach(() => {
    expect(serverErrors, `5xx: ${serverErrors.join("; ")}`).toEqual([]);
    expect(pageErrors, `pageerrors: ${pageErrors.join("; ")}`).toEqual([]);
    expect(consoleErrors, `console.error: ${consoleErrors.join("; ")}`).toEqual([]);
  });

  test("renders semantic chips, supports double-click inline PATCH, Favorites pin/unpin, and Trash restore/purge", async () => {
    await page.goto(`${baseURL}/admin/content/deals`);

    // 1. Semantic chips render.
    await expect(page.locator('a[href="mailto:ada@acme.example"]')).toBeVisible();
    await expect(page.getByText("1,200.00 USD")).toBeVisible();

    // 2. Double-click inline edit amount cell and commit with Enter.
    const acmeRow = page.locator("tr", { hasText: "Acme Enterprise" }).first();
    const amountCell = acmeRow.locator('td[data-grid-col="2"]');
    await amountCell.dblclick();
    const numInput = amountCell.locator('input[type="number"]');
    await expect(numInput).toBeVisible();
    await numInput.fill("2000");
    await numInput.press("Enter");
    await expect(acmeRow.getByText("2,000.00 USD")).toBeVisible();

    // 3. Pin Deals collection to Favorites -> appears in sidebar -> unpin removes it.
    const pinBtn = page.getByTestId("favorite-pin-button").first();
    await pinBtn.click();
    const favSection = page.getByTestId("sidebar-favorites");
    await expect(favSection).toBeVisible();
    await expect(favSection.getByText("Deals")).toBeVisible();
    await pinBtn.click();
    await expect(favSection).toHaveCount(0);

    // 4. Delete "Northstar Pilot" -> open Trash -> restore it.
    const northstarRow = page.locator("tr", { hasText: "Northstar Pilot" }).first();
    await northstarRow.locator('button[title="Delete"]').click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Delete" }).click();
    await expect(page.locator("tr", { hasText: "Northstar Pilot" })).toHaveCount(0);

    await page.getByTestId("list-overflow-menu").click();
    await page.getByRole("menuitem", { name: "Trash" }).click();
    const modal = page.getByRole("dialog");
    await expect(modal.getByText("Northstar Pilot")).toBeVisible();
    await modal.getByRole("button", { name: "Restore" }).click();
    await expect(modal.getByText("Trash is empty.")).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(page.locator("tr", { hasText: "Northstar Pilot" })).toBeVisible();

    // 5. Delete "Northstar Pilot" again and permanently purge via ConfirmDialog.
    await page.locator("tr", { hasText: "Northstar Pilot" }).first().locator('button[title="Delete"]').click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Delete" }).click();
    await page.getByTestId("list-overflow-menu").click();
    await page.getByRole("menuitem", { name: "Trash" }).click();
    await modal.getByRole("button", { name: "Delete permanently" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Delete permanently" }).click();
    await expect(modal.getByText("Trash is empty.")).toBeVisible();
  });
});

import { expect, type Page, test } from "@playwright/test";

import type { ComponentRecord } from "../src/types/domain";

const component: ComponentRecord = {
  purl: "pkg:maven/org.example/component-with-a-long-identifier@1.2.3",
  name: "example-library",
  version: "1.2.3",
  type: "maven",
  cpe: "cpe:2.3:a:example:library:1.2.3:*:*:*:*:*:*:*",
  vendor: "Example Foundation",
  license: "Apache-2.0",
  language: "Java",
  repository: "https://example.com/org/library",
  description: "A complete component description.\nThe second line stays readable.",
  publishDate: "2026-06-01T00:00:00Z",
  recordTime: "2026-10-29T00:00:00Z",
  sourceMissing: false,
};

async function openComponents(page: Page, data = component, admin = false) {
  await page.route("**/api/components", (route) => route.fulfill({ json: { data: [data] } }));
  await page.route("**/api/auth/me", (route) =>
    route.fulfill({
      json: { data: { email: admin ? "admin@argus.local" : "guest@argus.local", role: admin ? "admin" : "guest" } },
    }),
  );
  await page.goto("/");
  if ((page.viewportSize()?.width ?? 1440) <= 840) {
    await page.getByRole("button", { name: "展开导航", exact: true }).click();
  }
  await page.getByRole("button", { name: "Components", exact: true }).click();
  if ((page.viewportSize()?.width ?? 1440) <= 840) {
    await page.getByRole("button", { name: "折叠导航", exact: true }).click();
  }
  return page.getByRole("row", { name: `查看 ${data.name} 的详情` });
}

test("Guest opens complete read-only details, copies identifiers and returns focus", async ({
  page,
  context,
  request,
}) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  const row = await openComponents(page);
  await row.focus();
  await row.press("Enter");
  const drawer = page.getByRole("dialog", { name: component.name, exact: true });
  await expect(drawer).toBeVisible();
  for (const value of [
    component.purl,
    component.cpe!,
    component.vendor!,
    component.license!,
    component.language!,
    component.version,
    component.description!,
  ]) {
    await expect(drawer).toContainText(value);
  }
  await expect(drawer).toContainText("2026/06/01");
  await expect(drawer).toContainText("2026/10/29");
  await expect(drawer.locator("input, textarea, select")).toHaveCount(0);
  await expect(drawer.getByRole("button", { name: /编辑|删除|登录/ })).toHaveCount(0);
  await expect(drawer.getByRole("link")).toHaveAttribute("href", component.repository!);
  await expect(drawer.getByRole("link")).toHaveAttribute("rel", "noopener noreferrer");
  await drawer.getByRole("button", { name: "复制 PURL", exact: true }).click();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(component.purl);
  await page.keyboard.press("Escape");
  await expect(drawer).toHaveCount(0);
  await expect(row).toBeFocused();
  await row.press("Space");
  await expect(drawer).toBeVisible();
  await drawer.locator(".drawer-actions").getByRole("button", { name: "关闭", exact: true }).click();
  await expect(row).toBeFocused();
  expect((await request.post("/api/components", { data: component })).status()).toBe(403);
});

test("Guest details handle missing fields, unknown types and unsafe repository links on mobile", async ({ page }) => {
  for (const width of [320, 390]) {
    await page.setViewportSize({ width, height: 844 });
    const row = await openComponents(page, {
      ...component,
      type: "custom-ecosystem",
      purl: `${component.purl}?qualifier=${"long-value-".repeat(25)}`,
      cpe: null,
      license: null,
      publishDate: null,
      recordTime: null,
      repository: "javascript:alert('unsafe')",
      sourceMissing: true,
    });
    await row.click();
    const drawer = page.getByRole("dialog", { name: component.name, exact: true });
    await expect(drawer).toContainText("来源中已缺失");
    await expect(drawer).toContainText("custom-ecosystem");
    await expect(drawer.getByRole("link")).toHaveCount(0);
    await expect(drawer.locator("dd").filter({ hasText: /^—$/ })).toHaveCount(4);
    expect((await drawer.boundingBox())!.width).toBeCloseTo(width, 2);
    expect(await drawer.evaluate((node) => node.scrollWidth > node.clientWidth)).toBe(false);
    expect(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth)).toBe(false);
    const copy = drawer.getByRole("button", { name: "复制 PURL" });
    expect((await copy.boundingBox())?.height).toBeGreaterThanOrEqual(44);
    await page.keyboard.press("Escape");
    await expect(row).toBeFocused();
  }
});

test("Admin retains direct keyboard editing and can edit from the details drawer", async ({ page }) => {
  const row = await openComponents(page, component, true);
  const pencil = row.getByRole("button", { name: `编辑 ${component.name}`, exact: true });
  await pencil.focus();
  await pencil.press("Enter");
  const editor = page.getByRole("dialog", { name: "编辑组件", exact: true });
  await expect(editor).toBeVisible();
  await expect(editor).toHaveCSS("opacity", "1");
  await expect(page.locator(".component-detail-sheet")).toHaveCount(0);
  await page.keyboard.press("Escape");
  await expect(editor).toHaveCount(0);
  await row.focus();
  await row.press("Space");
  const drawer = page.getByRole("dialog", { name: component.name, exact: true });
  await expect(drawer).toBeVisible();
  await drawer.getByRole("button", { name: "编辑组件", exact: true }).click();
  await expect(editor).toBeVisible();
  await expect(editor).toHaveCSS("opacity", "1");
  await expect(editor.locator("#component-purl")).toHaveAttribute("readonly", "");
  await expect(editor.locator("#component-name")).toHaveValue(component.name);
  await page.keyboard.press("Escape");
  await expect(editor).toHaveCount(0);
  await expect(drawer).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(row).toBeFocused();
});

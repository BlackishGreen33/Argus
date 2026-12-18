import { expect, type Page, test } from "@playwright/test";

import type { OverviewData } from "../src/types/domain";

const overview: OverviewData = {
  severity: [
    { name: "CRITICAL", count: 2 },
    { name: "HIGH", count: 3 },
    { name: "MEDIUM", count: 4 },
    { name: "LOW", count: 1 },
  ],
  ecosystems: [
    { name: "maven", count: 900 },
    { name: "npm", count: 90 },
    { name: "pypi", count: 10 },
  ],
  openCritical: 2,
  openHigh: 3,
  riskIndex: 37,
  latestImport: null,
};

async function openOverview(page: Page, data = overview) {
  await page.route("**/api/overview", (route) => route.fulfill({ json: { data } }));
  await page.goto("/");
  if ((page.viewportSize()?.width ?? 1440) <= 840) {
    await page.getByRole("button", { name: "展开导航", exact: true }).click();
  }
  await page.getByRole("button", { name: "Overview", exact: true }).click();
  if ((page.viewportSize()?.width ?? 1440) <= 840) {
    await page.getByRole("button", { name: "折叠导航", exact: true }).click();
  }
  await expect(page.getByRole("heading", { name: "严重度分布", exact: true })).toBeVisible();
}

test("severity selection preserves exact counts, percentages and keyboard feedback", async ({ page }) => {
  await openOverview(page);
  const panel = page.getByRole("region", { name: "严重度分布" });
  const center = panel.locator(".severity-center");
  await expect(center.locator(".sr-only")).toHaveText("10");
  await expect(center).toContainText("已分级漏洞");
  await expect(panel.locator(".chart-share")).toHaveText(["20%", "30%", "40%", "10%"]);
  await expect(panel.locator(".severity-legend-item strong")).toHaveText(["2", "3", "4", "1"]);
  const high = panel.getByRole("button", { name: /^高/ });
  await high.focus();
  await high.press("Enter");
  await expect(high).toHaveAttribute("aria-pressed", "true");
  await expect(center.locator(".sr-only")).toHaveText("3");
  await expect(center).toContainText("高");
  await expect(panel.locator('[data-severity="CRITICAL"]')).toHaveCSS("opacity", "0.22");
  await high.press("Space");
  await expect(high).toHaveAttribute("aria-pressed", "false");
  await expect(center.locator(".sr-only")).toHaveText("10");
  await expect(high).toBeFocused();
  await expect(page.getByRole("meter", { name: "Argus Risk Index" })).toHaveAttribute("aria-valuenow", "37");
  await expect(page.locator(".ecosystem-label strong")).toHaveText(["900", "90", "10"]);
  await expect(page.locator(".chart-caption")).toHaveText(/候选关系数.*6/);
});

test("charts have real intermediate animation frames and settle at API proportions", async ({ page }) => {
  await page.addInitScript(() => {
    const samples: number[] = [];
    Object.assign(window, { severitySamples: samples });
    const sample = () => {
      const arc = document.querySelector('[data-severity="CRITICAL"]');
      if (arc) samples.push(parseFloat(getComputedStyle(arc).strokeDasharray));
      if (samples.length < 120) requestAnimationFrame(sample);
    };
    requestAnimationFrame(sample);
  });
  await openOverview(page);
  const arc = page.locator('[data-severity="CRITICAL"]');
  await expect
    .poll(() => arc.evaluate((node) => parseFloat(getComputedStyle(node).strokeDasharray)))
    .toBeCloseTo(18.8, 1);
  const samples = await page.evaluate(() => (window as unknown as { severitySamples: number[] }).severitySamples);
  expect(samples.some((value) => value === 0)).toBe(true);
  expect(samples.some((value) => value > 0 && value < 18.8)).toBe(true);
  const npm = page.locator('[data-ecosystem="npm"]');
  await expect
    .poll(() => npm.evaluate((node) => new DOMMatrixReadOnly(getComputedStyle(node).transform).a))
    .toBeCloseTo(0.1, 2);
  await expect
    .poll(() =>
      page
        .locator(".risk-meter-track > div")
        .evaluate((node) => new DOMMatrixReadOnly(getComputedStyle(node).transform).a),
    )
    .toBeCloseTo(0.37, 2);
});

test("reduced motion renders final chart geometry and supports updated data", async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
  await openOverview(page);
  const arc = page.locator('[data-severity="CRITICAL"]');
  expect(await arc.evaluate((node) => parseFloat(getComputedStyle(node).strokeDasharray))).toBeCloseTo(18.8, 1);
  expect(
    await page
      .locator('[data-ecosystem="npm"]')
      .evaluate((node) => new DOMMatrixReadOnly(getComputedStyle(node).transform).a),
  ).toBeCloseTo(0.1, 2);
  expect(
    await page
      .locator(".risk-meter-track > div")
      .evaluate((node) => new DOMMatrixReadOnly(getComputedStyle(node).transform).a),
  ).toBeCloseTo(0.37, 2);
  await page.route("**/api/overview", (route) =>
    route.fulfill({ json: { data: { ...overview, severity: [{ name: "CRITICAL", count: 1200 }], riskIndex: 100 } } }),
  );
  await page.reload();
  await page.getByRole("button", { name: "Overview", exact: true }).click();
  await expect(page.locator(".severity-center .sr-only")).toHaveText("1,200");
  await expect(page.locator(".chart-share")).toHaveText("100%");
  expect(
    await page
      .locator('[data-severity="CRITICAL"]')
      .evaluate((node) => parseFloat(getComputedStyle(node).strokeDasharray)),
  ).toBe(100);
  await expect(page.getByRole("meter")).toHaveAttribute("aria-valuenow", "100");
  await expect(page.locator(".severity-legend-item")).toHaveCount(1);
});

test("zero data is explicit and never creates NaN geometry", async ({ page }) => {
  await openOverview(page, {
    ...overview,
    severity: overview.severity.map((item) => ({ ...item, count: 0 })),
    ecosystems: [],
    riskIndex: 0,
  });
  await expect(page.getByText("暂无已分级漏洞", { exact: true })).toBeVisible();
  await expect(page.getByText("暂无生态系统数据", { exact: true })).toBeVisible();
  await expect(page.locator(".severity-donut")).toHaveCount(0);
  await expect(page.getByRole("meter")).toHaveAttribute("aria-valuenow", "0");
  expect(await page.locator(".overview-grid").innerHTML()).not.toMatch(/NaN|Infinity/);
});

test("chart legends stay usable at narrow widths and across themes and locales", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", (error) => errors.push(error.message));
  for (const width of [1440, 1024, 390, 320]) {
    await page.setViewportSize({ width, height: 1000 });
    await openOverview(page);
    const critical = page.locator(".severity-legend-item").first();
    await critical.click();
    await expect(critical).toHaveAttribute("aria-pressed", "true");
    expect((await critical.boundingBox())!.height).toBeGreaterThanOrEqual(44);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  }
  const fills: string[] = [];
  for (const theme of ["terracotta", "olive", "graphite"]) {
    await page.evaluate((value) => document.documentElement.setAttribute("data-theme", value), theme);
    await expect(page.locator(".severity-legend-item").first()).toBeVisible();
    fills.push(
      await page
        .locator(".ecosystem-fill")
        .first()
        .evaluate((node) => getComputedStyle(node).backgroundColor),
    );
  }
  expect(new Set(fills).size).toBe(3);
  await page.setViewportSize({ width: 1440, height: 1000 });
  for (const [locale, label] of [
    ["en", "Classified CVEs"],
    ["zh-TW", "已分級漏洞"],
  ]) {
    await page.evaluate((value) => localStorage.setItem("argus_locale", value), locale);
    for (const width of [1440, 320]) {
      await page.setViewportSize({ width, height: 1000 });
      await page.reload();
      const navToggle = page.locator('[aria-controls="app-sidebar-nav app-sidebar-footer"]');
      if (width <= 840) await navToggle.click();
      await page.getByRole("button", { name: "Overview", exact: true }).click();
      if (width <= 840) await navToggle.click();
      await expect(page.locator(".severity-center")).toContainText(label);
      await expect(page.locator(".ecosystem-ranking")).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
      const refresh = (await page.locator(".overview-page-heading button[data-state]").boundingBox())!;
      expect(refresh.x + refresh.width).toBeLessThanOrEqual(width);
    }
  }
  expect(errors).toEqual([]);
});

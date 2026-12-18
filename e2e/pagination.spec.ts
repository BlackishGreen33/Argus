import { expect, test } from "@playwright/test";

import type { ComponentRecord, CveRecord } from "../src/types/domain";

for (const width of [1440, 320]) {
  for (const section of ["Triage", "Components"]) {
    test(`${section} keeps page 6 and the last page visible at ${width}px`, async ({ page, request }) => {
      await page.setViewportSize({ width, height: 1000 });
      const cve = ((await (await request.get("/api/cves")).json()).data as CveRecord[])[0];
      const component = ((await (await request.get("/api/components")).json()).data as ComponentRecord[])[0];
      await page.route("**/api/cves?*", async (route) => {
        const params = new URL(route.request().url()).searchParams;
        const current = Number(params.get("page"));
        const pageSize = Number(params.get("pageSize"));
        const total = 137;
        await route.fulfill({
          json: {
            data: Array.from({ length: Math.min(pageSize, total - (current - 1) * pageSize) }, (_, index) => ({
              ...cve,
              cveId: `CVE-2099-${1000 + (current - 1) * pageSize + index}`,
            })),
            meta: { total, page: current, pageSize },
          },
        });
      });
      await page.route("**/api/components", (route) =>
        route.fulfill({
          json: {
            data: Array.from({ length: 277 }, (_, index) => ({
              ...component,
              purl: `pkg:npm/pagination-${index}@1.0.0`,
              name: `pagination-${index}`,
            })),
          },
        }),
      );
      await page.goto("/");
      if (section === "Components") {
        if (width <= 840) await page.getByRole("button", { name: "展开导航", exact: true }).click();
        await page.getByRole("button", { name: section, exact: true }).click();
        if (width <= 840) await page.getByRole("button", { name: "折叠导航", exact: true }).click();
      }
      const nav = page.getByRole("navigation", { name: "分页" });
      const active = nav.locator('[aria-current="page"]');
      const next = nav.getByRole("link", { name: "下一页", exact: true });
      const previous = nav.getByRole("link", { name: "上一页", exact: true });
      await expect(active).toHaveText("1");
      await expect(previous).toHaveAttribute("aria-disabled", "true");
      for (let current = 2; current <= 6; current++) {
        await next.click();
        await expect(active).toHaveText(String(current));
      }
      await expect(active).toBeVisible();
      const last = section === "Triage" ? 14 : 12;
      for (let current = 7; current <= last; current++) {
        await next.click();
        await expect(active).toHaveText(String(current));
      }
      await expect(next).toHaveAttribute("aria-disabled", "true");
      await expect(active).toBeVisible();
      await previous.focus();
      await previous.press("Enter");
      await expect(active).toHaveText(String(last - 1));
      await expect(nav.locator('[data-slot="pagination-link"]')).toHaveCount(7);
      expect(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth)).toBe(false);
    });
  }
}

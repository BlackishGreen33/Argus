import { beforeEach, expect, it, vi } from "vitest";
vi.mock("server-only", () => ({}));
vi.mock("@/server/db/prisma", () => ({ prisma: {} }));

beforeEach(() => {
  vi.resetModules();
  vi.stubEnv("DEMO_MODE", "true");
  vi.stubEnv("ARGUS_GO_URL", "");
  vi.stubEnv("UPSTASH_REDIS_REST_URL", "");
});
it("rejects invalid enum, numeric and empty paging input", async () => {
  const { app } = await import("@/server/api/app");
  for (const query of ["status=BOGUS", "severity=BOGUS", "page=abc", "page=", "page=1.5"]) {
    expect((await app.request(`/api/cves?${query}`)).status, query).toBe(400);
  }
});
it("documents every business endpoint with request schemas", async () => {
  const { app } = await import("@/server/api/app");
  const docs = await app.request("/api/docs");
  expect(docs.status).toBe(200);
  expect(await docs.text()).toContain('href="/api/openapi.json"');
  const openApi = await app.request("/api/openapi.json");
  expect(openApi.status).toBe(200);
  const doc = await openApi.json();
  expect(doc.paths["/api/cves"].get.parameters).toBeDefined();
  expect(doc.paths["/api/components"].post.requestBody).toBeDefined();
  expect(doc.paths["/api/imports/{id}/merge"].post).toBeDefined();
  expect(doc.paths["/api/auth/callback"].get).toBeDefined();
});
it("rejects cross-origin cookie-authenticated mutations", async () => {
  const { app } = await import("@/server/api/app");
  const response = await app.request("/api/auth/login", {
    method: "POST",
    headers: { origin: "https://evil.example", "content-type": "application/json" },
    body: JSON.stringify({ email: "admin@argus.local", password: "demo" }),
  });
  expect(response.status).toBe(403);
});
it("rejects an unsigned public worker in production", async () => {
  vi.stubEnv("DEMO_MODE", "false");
  const { app } = await import("@/server/api/app");
  expect(
    (await app.request("/api/import-worker", { method: "POST", body: JSON.stringify({ jobId: "none" }) })).status,
  ).toBe(503);
});

it("passes validated reads to Go and never sends a guest mutation", async () => {
  vi.stubEnv("ARGUS_GO_URL", "http://go.internal");
  vi.stubEnv("ARGUS_GO_TOKEN", "x".repeat(32));
  const forward = vi.fn().mockResolvedValueOnce(Response.json({ data: [], total: 0, page: 2, pageSize: 10 }));
  vi.stubGlobal("fetch", forward);
  try {
    const { app } = await import("@/server/api/app");
    const url = "/api/cves?page=2&severity=HIGH";
    expect(await (await app.request(url)).json()).toEqual({ data: [], meta: { total: 0, page: 2, pageSize: 10 } });
    expect(forward.mock.calls[0]?.[0].pathname).toBe("/listCves");
    expect(JSON.parse(forward.mock.calls[0]?.[1].body)).toEqual({ page: 2, pageSize: 10, severity: "HIGH" });

    expect((await app.request("/api/cves/CVE-2026-9999", { method: "DELETE" })).status).toBe(403);
    expect(forward).toHaveBeenCalledTimes(1);

    forward.mockRejectedValueOnce(new Error("unreachable"));
    const response = await app.request(url);
    expect(response.status).toBe(503);
    expect(await response.json()).toMatchObject({ ok: false, error: { message: expect.any(String) } });
  } finally {
    vi.unstubAllGlobals();
  }
});

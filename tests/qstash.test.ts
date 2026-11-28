import { afterEach, beforeEach, expect, it, vi } from "vitest";

vi.mock("server-only", () => ({}));

beforeEach(() => {
  vi.resetModules();
  vi.stubEnv("QSTASH_URL", "https://qstash-us-east-1.upstash.io");
  vi.stubEnv("QSTASH_TOKEN", "test-token");
  vi.stubEnv("QSTASH_CURRENT_SIGNING_KEY", "test-current-key");
  vi.stubEnv("QSTASH_NEXT_SIGNING_KEY", "test-next-key");
  vi.stubEnv("IMPORT_WORKER_URL", "https://argus.example.test/api/import-worker");
});

afterEach(() => {
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
});

it("publishes to the QStash API with the Argus worker as the destination", async () => {
  const fetchMock = vi.fn<typeof fetch>().mockResolvedValue(Response.json({ messageId: "test-message" }));
  vi.stubGlobal("fetch", fetchMock);
  const { importWorkerUrl, qstash } = await import("@/server/jobs/qstash");
  const url = importWorkerUrl();

  expect(url).toBe("https://argus.example.test/api/import-worker");
  if (!qstash || !url) throw new Error("Expected a configured import queue");
  await qstash.publishJSON({ url, body: { jobId: "test-job" } });

  expect(fetchMock).toHaveBeenCalledExactlyOnceWith(
    "https://qstash-us-east-1.upstash.io/v2/publish/https://argus.example.test/api/import-worker",
    expect.objectContaining({ method: "POST" }),
  );
});

it("does not use the QStash API or a deployment URL as a worker destination", async () => {
  vi.stubEnv("IMPORT_WORKER_URL", "https://qstash-us-east-1.upstash.io");
  vi.stubEnv("VERCEL_URL", "protected-deployment.example.test");
  const { importWorkerUrl } = await import("@/server/jobs/qstash");

  expect(importWorkerUrl()).toBeNull();
  vi.stubEnv("IMPORT_WORKER_URL", "");
  expect(importWorkerUrl()).toBeNull();
});

it("does not enable publishing unless the worker can verify signatures", async () => {
  vi.stubEnv("QSTASH_NEXT_SIGNING_KEY", "");
  const { qstash, qstashReceiver } = await import("@/server/jobs/qstash");

  expect(qstashReceiver).toBeNull();
  expect(qstash).toBeNull();
});

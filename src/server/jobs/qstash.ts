import "server-only";

import { Client, Receiver } from "@upstash/qstash";

const token = process.env.QSTASH_TOKEN?.trim();
const baseUrl = process.env.QSTASH_URL?.trim();
const currentSigningKey = process.env.QSTASH_CURRENT_SIGNING_KEY?.trim();
const nextSigningKey = process.env.QSTASH_NEXT_SIGNING_KEY?.trim();

export const qstashReceiver =
  currentSigningKey && nextSigningKey
    ? new Receiver({
        currentSigningKey,
        nextSigningKey,
      })
    : null;

export const qstash = token && baseUrl && qstashReceiver ? new Client({ token, baseUrl }) : null;

export function importWorkerUrl() {
  const url = URL.parse(process.env.IMPORT_WORKER_URL?.trim() ?? "");
  if (url?.pathname !== "/api/import-worker") return null;
  if (url.protocol !== "https:" && url.protocol !== "http:") return null;
  return url.href;
}

export async function publishImportIfAvailable(jobId: string, actorEmail: string) {
  const url = importWorkerUrl();
  if (!qstash || !url) return false;
  try {
    await qstash.publishJSON({ url, body: { jobId, actorEmail }, retries: 3 });
    return true;
  } catch {
    return false;
  }
}

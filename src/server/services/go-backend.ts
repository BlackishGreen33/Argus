import "server-only";

import { serverMessages } from "@/i18n/server";

export class GoBackendError extends Error {
  constructor(
    readonly status: 400 | 409 | 502 | 503,
    message: string,
  ) {
    super(message);
  }
}

export function usesGoBackend() {
  return Boolean(process.env.ARGUS_GO_URL);
}

export async function requestGo<T>(operation: string, input?: object): Promise<T> {
  const credential = process.env.ARGUS_GO_TOKEN;
  const configuredUrl = process.env.ARGUS_GO_URL;
  let response: Response;
  try {
    if (!configuredUrl || !credential || credential.length < 32) throw new Error("Missing configuration");
    const endpoint = new URL("/" + operation, configuredUrl);
    if (endpoint.protocol !== "https:" && endpoint.protocol !== "http:") throw new Error("Invalid protocol");
    if (endpoint.username || endpoint.password) throw new Error("Unexpected URL credentials");
    response = await fetch(endpoint, {
      method: input ? "POST" : "GET",
      body: input && JSON.stringify(input),
      headers: {
        authorization: "Bearer " + credential,
        ...(input && { "content-type": "application/json" }),
      },
      cache: "no-store",
      redirect: "error",
      signal: AbortSignal.timeout(55_000),
    });
  } catch {
    throw new GoBackendError(503, serverMessages.api.goBackendUnavailable);
  }

  if (response.status === 400) throw new GoBackendError(400, serverMessages.api.invalidRequest);
  if (response.status === 409) throw new GoBackendError(409, serverMessages.api.componentAlreadyExists);
  if (!response.ok) throw new GoBackendError(502, serverMessages.api.goBackendFailed);
  try {
    return (await response.json()) as T;
  } catch {
    throw new GoBackendError(502, serverMessages.api.goBackendInvalidResponse);
  }
}

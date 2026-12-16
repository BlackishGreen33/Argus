import "server-only";

import { publishImportIfAvailable } from "@/server/jobs/qstash";
import * as components from "@/server/services/component.service";
import * as cves from "@/server/services/cve.service";
import { requestGo, usesGoBackend } from "@/server/services/go-backend";
import * as imports from "@/server/services/import.service";
import { overview as nodeOverview } from "@/server/services/overview.service";
import type { ImportJob } from "@/types/domain";

function withGo<Args extends unknown[], Result>(
  operation: string,
  local: (...args: Args) => Promise<Result>,
  input: (...args: Args) => object,
) {
  return (...args: Args): Promise<Result> =>
    usesGoBackend() ? requestGo<Result>(operation, input(...args)) : local(...args);
}

export const listCves = withGo("listCves", cves.listCves, (filters) => filters ?? {});
export const getCve = withGo("getCve", cves.getCve, (id) => ({ id }));
export const updateCve = withGo("updateCve", cves.updateCve, (id, patch, actorEmail) => ({ id, patch, actorEmail }));
export const updateStatus = withGo("updateStatus", cves.updateStatus, (id, status, actorEmail) => ({
  id,
  status,
  actorEmail,
}));
export const batchUpdateStatus = withGo("batchUpdateStatus", cves.batchUpdateStatus, (ids, status, actorEmail) => ({
  ids,
  status,
  actorEmail,
}));
export const deleteCve = withGo("deleteCve", cves.deleteCve, (id, actorEmail) => ({ id, actorEmail }));

export const listComponents = withGo("listComponents", components.listComponents, (query) => ({ query }));
export const createComponent = withGo("createComponent", components.createComponent, (component, actorEmail) => ({
  component,
  actorEmail,
}));
export const updateComponent = withGo("updateComponent", components.updateComponent, (id, patch, actorEmail) => ({
  id,
  patch,
  actorEmail,
}));
export const deleteComponent = withGo("deleteComponent", components.deleteComponent, (id, actorEmail) => ({
  id,
  actorEmail,
}));
export const updateCandidate = withGo("updateCandidate", components.updateCandidate, (id, status, actorEmail) => ({
  id,
  status,
  actorEmail,
}));

export const overview = withGo("overview", nodeOverview, () => ({}));
export const listAuditEvents = withGo("listAuditEvents", imports.listAuditEvents, () => ({}));
export const getImportJob = withGo("getImportJob", imports.getImportJob, (id) => ({ id }));
export const prepareImportJob = withGo("prepareImportJob", imports.prepareImportJob, (id, actorEmail) => ({
  id,
  actorEmail,
}));
export const mergeImportJob = withGo("mergeImportJob", imports.mergeImportJob, (id, actorEmail) => ({
  id,
  actorEmail,
}));

async function dispatchGoImport(job: ImportJob, actorEmail: string) {
  if (process.env.DEMO_MODE === "false" && (await publishImportIfAvailable(job.id, actorEmail))) return job;
  return (await requestGo<ImportJob | null>("prepareImportJob", { id: job.id, actorEmail })) ?? job;
}

export async function createImportJob(actorEmail: string) {
  if (!usesGoBackend()) return imports.createImportJob(actorEmail);
  const job = await requestGo<ImportJob>("createImportJob", { actorEmail });
  const prepared = await dispatchGoImport(job, actorEmail);
  return process.env.DEMO_MODE === "false" ? job : prepared;
}

export async function retryImportJob(id: string, actorEmail: string) {
  if (!usesGoBackend()) return imports.retryImportJob(id, actorEmail);
  const job = await requestGo<ImportJob | null>("retryImportJob", { id, actorEmail });
  return job?.status === "QUEUED" ? dispatchGoImport(job, actorEmail) : job;
}

import { keepPreviousData, queryOptions, useQuery } from "@tanstack/react-query";

import { request } from "@/client/http";
import type { ComponentRecord, CveRecord, OverviewData } from "@/types/domain";

type CveResponse = { data: CveRecord[]; meta?: { total: number; page: number; pageSize: number } };
type ComponentResponse = { data: ComponentRecord[] };
type OverviewResponse = { data: OverviewData };
type UserResponse = { data: { email: string; role: string } };

export const argusQueryKeys = {
  all: ["argus"] as const,
  cves: (params: {
    query: string;
    page: number;
    pageSize: number;
    severity: string;
    status: string;
    ecosystem: string;
  }) => ["argus", "cves", params] as const,
  cve: (cveId: string) => ["argus", "cve", cveId] as const,
  components: () => ["argus", "components"] as const,
  overview: () => ["argus", "overview"] as const,
  user: () => ["argus", "user"] as const,
};

export function cveDetailOptions(cveId: string) {
  return queryOptions({
    queryKey: argusQueryKeys.cve(cveId),
    queryFn: ({ signal }) => request<{ data: CveRecord }>(`/api/cves/${encodeURIComponent(cveId)}`, { signal }),
    staleTime: 10_000,
  });
}

export function useArgusQueries(params: {
  query: string;
  page: number;
  pageSize: number;
  severity: string;
  status: string;
  ecosystem: string;
}) {
  const cves = useQuery({
    queryKey: argusQueryKeys.cves(params),
    queryFn: ({ signal }) => {
      const search = new URLSearchParams({
        query: params.query,
        page: String(params.page),
        pageSize: String(params.pageSize),
      });
      if (params.severity) search.set("severity", params.severity);
      if (params.status) search.set("status", params.status);
      if (params.ecosystem) search.set("ecosystem", params.ecosystem);
      return request<CveResponse>(`/api/cves?${search.toString()}`, { signal });
    },
    placeholderData: keepPreviousData,
    staleTime: 10_000,
    refetchOnWindowFocus: false,
  });
  const components = useQuery({
    queryKey: argusQueryKeys.components(),
    queryFn: () => request<ComponentResponse>("/api/components"),
    staleTime: 60_000,
    refetchOnWindowFocus: false,
  });
  const overview = useQuery({
    queryKey: argusQueryKeys.overview(),
    queryFn: () => request<OverviewResponse>("/api/overview"),
    staleTime: 30_000,
    refetchOnWindowFocus: false,
  });
  const user = useQuery({
    queryKey: argusQueryKeys.user(),
    queryFn: () => request<UserResponse>("/api/auth/me"),
    staleTime: 60_000,
    gcTime: 5 * 60_000,
    retry: 1,
    refetchOnWindowFocus: false,
  });

  return { cves, components, overview, user };
}

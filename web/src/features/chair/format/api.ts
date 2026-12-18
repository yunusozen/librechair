import { queryOptions, useMutation, useQueryClient } from "@tanstack/react-query";
import { ApiError, call, client, type Schemas } from "@/lib/api";
import { isActive } from "../ai/api";

export type FormatRules = Schemas["FormatRules"];
export type FormatOverview = Schemas["FormatOverview"];
export type FormatOverviewItem = Schemas["FormatOverviewItem"];
export type FormatCheck = Schemas["FormatCheck"];
export type FormatItem = Schemas["FormatItem"];

const POLL_MS = 10_000;

export const formatKeys = {
  all: (slug: string) => ["conference", slug, "format"] as const,
  rules: (slug: string) => ["conference", slug, "format", "rules"] as const,
  overview: (slug: string) => ["conference", slug, "format", "overview"] as const,
  check: (slug: string, id: string) => ["conference", slug, "format", "check", id] as const,
};

export const formatRulesQuery = (slug: string) =>
  queryOptions({
    queryKey: formatKeys.rules(slug),
    queryFn: () => call(client.GET("/api/conferences/{slug}/ai/format-rules", { params: { path: { slug } } })),
  });

export const formatOverviewQuery = (slug: string) =>
  queryOptions({
    queryKey: formatKeys.overview(slug),
    queryFn: () => call(client.GET("/api/conferences/{slug}/ai/format-checks", { params: { path: { slug } } })),
    refetchInterval: (q) => (q.state.data?.items.some((i) => isActive(i.status)) ? POLL_MS : false),
  });

export const formatCheckQuery = (slug: string, submissionId: string) =>
  queryOptions({
    queryKey: formatKeys.check(slug, submissionId),
    queryFn: () => call(client.GET("/api/conferences/{slug}/ai/format-checks/{submissionId}", { params: { path: { slug, submissionId } } })),
    retry: false,
  });

export function useSaveRules(slug: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (rules: string) => call(client.PUT("/api/conferences/{slug}/ai/format-rules", { params: { path: { slug } }, body: { rules } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: formatKeys.all(slug) }),
  });
}

export function useUploadTemplate(slug: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (file: File) => {
      const r = await client.PUT("/api/conferences/{slug}/ai/format-rules/template", {
        params: { path: { slug }, query: { name: file.name } },
        body: file as unknown as string,
        bodySerializer: (b: unknown) => b as BodyInit,
        headers: { "Content-Type": "application/pdf" },
      });
      return call(Promise.resolve(r));
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: formatKeys.all(slug) }),
  });
}

export function useDeleteTemplate(slug: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => call(client.DELETE("/api/conferences/{slug}/ai/format-rules/template", { params: { path: { slug } } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: formatKeys.all(slug) }),
  });
}

export function useCheckAll(slug: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => call(client.POST("/api/conferences/{slug}/ai/format-checks/check-all", { params: { path: { slug } } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: formatKeys.all(slug) }),
  });
}

export function useRerunCheck(slug: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (submissionId: string) =>
      call(client.POST("/api/conferences/{slug}/ai/format-checks/{submissionId}/rerun", { params: { path: { slug, submissionId } } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: formatKeys.all(slug) }),
  });
}

export function formatErrorText(e: unknown): string {
  if (e instanceof ApiError) {
    if (e.code === "ai_unavailable") return "AI assistance is not available: the server has no AI provider configured or it is switched off for this conference.";
    if (e.code === "no_rules") return "Save the format rules first.";
    if (e.code === "no_camera_ready") return "This paper has no camera-ready file.";
    return e.message;
  }
  return "Network error. Please try again.";
}

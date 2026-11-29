import { queryOptions, useMutation, useQueryClient } from "@tanstack/react-query";
import { ApiError, call, client, type Schemas } from "@/lib/api";

export type AiOverview = Schemas["AiOverview"];
export type AiOverviewItem = Schemas["AiOverviewItem"];
export type AiAnalysis = Schemas["AiAnalysis"];
export type AiDraft = Schemas["AiDraft"];
export type AiWarnings = Schemas["AiWarnings"];
export type AiStatus = Schemas["AiStatus"];

/** Polling interval while any analysis is queued or running. */
export const AI_POLL_MS = 10_000;

export const isActive = (s: AiStatus) => s === "pending" || s === "running";

export const aiKeys = {
  all: (slug: string) => ["conference", slug, "ai"] as const,
  overview: (slug: string) => ["conference", slug, "ai", "overview"] as const,
  analysis: (slug: string, id: string) => ["conference", slug, "ai", "analysis", id] as const,
};

export const aiOverviewQuery = (slug: string) =>
  queryOptions({
    queryKey: aiKeys.overview(slug),
    queryFn: () => call(client.GET("/api/conferences/{slug}/ai/analyses", { params: { path: { slug } } })),
    refetchInterval: (q) => (q.state.data?.items.some((i) => isActive(i.status)) ? AI_POLL_MS : false),
  });

export const aiAnalysisQuery = (slug: string, submissionId: string) =>
  queryOptions({
    queryKey: aiKeys.analysis(slug, submissionId),
    queryFn: () => call(client.GET("/api/conferences/{slug}/ai/analyses/{submissionId}", { params: { path: { slug, submissionId } } })),
    retry: false,
    refetchInterval: (q) => (q.state.data && isActive(q.state.data.status) ? AI_POLL_MS : false),
  });

export function useAnalyzeAll(slug: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => call(client.POST("/api/conferences/{slug}/ai/analyze-all", { params: { path: { slug } } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: aiKeys.all(slug) }),
  });
}

export function useRerun(slug: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (submissionId: string) =>
      call(client.POST("/api/conferences/{slug}/ai/analyses/{submissionId}/rerun", { params: { path: { slug, submissionId } } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: aiKeys.all(slug) }),
  });
}

/** Friendly text for errors from analyze-all / rerun (409 ai_unavailable, no_paper). */
export function aiErrorText(e: unknown): string {
  if (e instanceof ApiError) {
    if (e.code === "ai_unavailable") return "AI assistance is not available: the server has no AI provider configured or it is switched off for this conference.";
    if (e.code === "no_paper") return "This submission has no uploaded paper yet, so there is nothing to analyse.";
    return e.message;
  }
  return "Network error. Please try again.";
}

/** 1234 -> "1.2 k", 1_234_567 -> "1.2 M". */
export function formatTokens(n: number): string {
  if (n < 1000) return String(n);
  const fmt = (v: number) => (v >= 100 ? Math.round(v).toString() : (Math.round(v * 10) / 10).toString());
  if (n < 1_000_000) return `${fmt(n / 1000)} k`;
  if (n < 1_000_000_000) return `${fmt(n / 1_000_000)} M`;
  return `${fmt(n / 1_000_000_000)} B`;
}

export function warningTotal(w: AiWarnings): number {
  return w.anonymity.length + w.scope.length + w.format.length;
}

export const aiPaths = {
  settings: (slug: string) => `/conferences/${encodeURIComponent(slug)}/manage/settings`,
};

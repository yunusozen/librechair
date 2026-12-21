import { queryOptions, useMutation, useQueryClient } from "@tanstack/react-query";
import { ApiError, call, client, type Schemas } from "@/lib/api";
import { reviewKeys } from "../review/api";

export type SubDecisionRow = Schemas["SubDecisionRow"];
export type DocIssued = Schemas["DocIssued"];
export type DocKind = Schemas["DocKind"];
export type DocIssueInput = Schemas["DocIssueInput"];
export type DocIssueResult = Schemas["DocIssueResult"];
/** Decision values accepted by PUT /decisions ("submitted" clears a decision). */
export type DecisionValue = "accepted" | "rejected" | "submitted";
export interface DecisionItem {
  submissionId: string;
  decision: DecisionValue;
  note: string;
}

/** Query keys: decisions under ["conference", slug, "decisions"], documents under ["conference", slug, "documents"]. */
export const decisionKeys = {
  all: (slug: string) => ["conference", slug, "decisions"] as const,
};
export const documentKeys = {
  all: (slug: string) => ["conference", slug, "documents"] as const,
  list: (slug: string, kind: DocKind) => ["conference", slug, "documents", kind] as const,
};

export const decisionsQuery = (slug: string) =>
  queryOptions({
    queryKey: decisionKeys.all(slug),
    queryFn: () => call(client.GET("/api/conferences/{slug}/decisions", { params: { path: { slug } } })),
  });

export const documentsQuery = (slug: string, kind: DocKind) =>
  queryOptions({
    queryKey: documentKeys.list(slug, kind),
    queryFn: () => call(client.GET("/api/conferences/{slug}/documents", { params: { path: { slug }, query: { kind } } })),
  });

/** Current decision of a row ("submitted" = undecided). Withdrawn rows are not decidable. */
export function decisionOf(r: SubDecisionRow): DecisionValue {
  return r.status === "accepted" || r.status === "rejected" ? r.status : "submitted";
}

export const isDecided = (r: SubDecisionRow) => r.status === "accepted" || r.status === "rejected";

function useInvalidateDecisions(slug: string) {
  const qc = useQueryClient();
  return () =>
    Promise.all([
      qc.invalidateQueries({ queryKey: decisionKeys.all(slug) }),
      qc.invalidateQueries({ queryKey: reviewKeys.overview(slug) }),
    ]);
}

/** PUT decisions; merges the returned rows into the cache immediately, then refetches. */
export function useSetDecisions(slug: string) {
  const qc = useQueryClient();
  const invalidate = useInvalidateDecisions(slug);
  return useMutation({
    mutationFn: (items: DecisionItem[]) => call(client.PUT("/api/conferences/{slug}/decisions", { params: { path: { slug } }, body: { items } })),
    onSuccess: (updated) => {
      const byId = new Map(updated.map((r) => [r.submissionId, r]));
      qc.setQueryData<SubDecisionRow[]>(decisionKeys.all(slug), (old) => old?.map((r) => byId.get(r.submissionId) ?? r));
      void invalidate();
    },
  });
}

export function useNotifyDecisions(slug: string) {
  const invalidate = useInvalidateDecisions(slug);
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (submissionIds: string[]) =>
      call(client.POST("/api/conferences/{slug}/decisions/notify", { params: { path: { slug } }, body: { submissionIds } })),
    onSuccess: () => {
      void invalidate();
      // Accepted papers get their acceptance letter on notification.
      void qc.invalidateQueries({ queryKey: documentKeys.all(slug) });
    },
  });
}

export function useMarkPresented(slug: string) {
  const invalidate = useInvalidateDecisions(slug);
  return useMutation({
    mutationFn: (body: { submissionIds: string[]; presented: boolean }) =>
      call(client.POST("/api/conferences/{slug}/presented", { params: { path: { slug } }, body })),
    onSuccess: () => void invalidate(),
  });
}

/**
 * Issue certificates or acceptance letters. NOTE: an empty submissionIds list means "all" on the server
 * (all presented papers / all accepted papers), so callers must not pass an empty selection by accident.
 */
export function useIssueDocuments(slug: string, kind: DocKind) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: DocIssueInput) =>
      kind === "certificate"
        ? call(client.POST("/api/conferences/{slug}/documents/certificates", { params: { path: { slug } }, body }))
        : call(client.POST("/api/conferences/{slug}/documents/acceptance-letters", { params: { path: { slug } }, body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: documentKeys.all(slug) }),
  });
}

export function isPdfUnavailable(e: unknown): boolean {
  return e instanceof ApiError && (e.code === "pdf_unavailable" || e.status === 503);
}

export function docErrorText(e: unknown): string {
  if (isPdfUnavailable(e)) return "PDF rendering is not configured on the server, so documents cannot be generated. Ask the site administrator to set it up.";
  if (e instanceof ApiError) return e.message;
  return "Network error. Please try again.";
}

/** Non-revoked documents per submission. */
export function countBySubmission(docs: DocIssued[] | undefined): Map<string, DocIssued[]> {
  const m = new Map<string, DocIssued[]>();
  for (const d of docs ?? []) {
    if (d.revoked || !d.submissionId) continue;
    const list = m.get(d.submissionId);
    if (list) list.push(d);
    else m.set(d.submissionId, [d]);
  }
  return m;
}

/** "3 Dec" (adds the year when it is not the current year) in the conference time zone. */
export function shortDate(iso: string, timeZone: string): string {
  const d = new Date(iso);
  const opts: Intl.DateTimeFormatOptions = { day: "numeric", month: "short" };
  try {
    const sameYear = new Intl.DateTimeFormat("en-GB", { year: "numeric", timeZone }).format(d) === new Intl.DateTimeFormat("en-GB", { year: "numeric", timeZone }).format(new Date());
    return new Intl.DateTimeFormat("en-GB", { ...opts, ...(sameYear ? {} : { year: "numeric" }), timeZone }).format(d);
  } catch {
    return new Intl.DateTimeFormat("en-GB", opts).format(d);
  }
}

export const managePaths = {
  settings: (slug: string) => `/conferences/${encodeURIComponent(slug)}/manage/settings`,
  decisions: (slug: string) => `/conferences/${encodeURIComponent(slug)}/manage/decisions`,
  presented: (slug: string) => `/conferences/${encodeURIComponent(slug)}/manage/presented`,
};

export const plural = (n: number, one: string, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;

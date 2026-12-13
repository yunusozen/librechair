import { queryOptions, useMutation, useQueryClient } from "@tanstack/react-query";
import { useNavigate, useParams } from "@tanstack/react-router";
import { ApiError, call, client, type Schemas } from "@/lib/api";

export type RevOverview = Schemas["RevOverview"];
export type RevOverviewRow = Schemas["RevOverviewRow"];
export type RevReviewerChip = Schemas["RevReviewerChip"];
export type RevAssignmentData = Schemas["RevAssignmentData"];
export type RevReviewerInfo = Schemas["RevReviewerInfo"];
export type RevAssignmentRef = Schemas["RevAssignmentRef"];
export type RevAutoAssignResult = Schemas["RevAutoAssignResult"];
export type RevChairPaper = Schemas["RevChairPaper"];
export type RevReview = Schemas["RevReview"];
export type RevComment = Schemas["RevComment"];
export type RevPreference = Schemas["RevPreference"];
export type RevAssignmentStatus = Schemas["RevAssignmentStatus"];
export type AssignmentPaper = RevAssignmentData["papers"][number];
export type AssignmentConflict = RevAssignmentData["conflicts"][number];

/** Query keys for the chair review screens (all under ["conference", slug, "review"]). */
export const reviewKeys = {
  all: (slug: string) => ["conference", slug, "review"] as const,
  overview: (slug: string) => ["conference", slug, "review", "overview"] as const,
  assignmentData: (slug: string) => ["conference", slug, "review", "assignment-data"] as const,
  paper: (slug: string, id: string) => ["conference", slug, "review", "paper", id] as const,
  discussion: (slug: string, id: string) => ["conference", slug, "review", "paper", id, "discussion"] as const,
};

export const overviewQuery = (slug: string) =>
  queryOptions({
    queryKey: reviewKeys.overview(slug),
    queryFn: () => call(client.GET("/api/conferences/{slug}/review/overview", { params: { path: { slug } } })),
  });

export const assignmentDataQuery = (slug: string) =>
  queryOptions({
    queryKey: reviewKeys.assignmentData(slug),
    queryFn: () => call(client.GET("/api/conferences/{slug}/review/assignment-data", { params: { path: { slug } } })),
  });

export const chairPaperQuery = (slug: string, submissionId: string) =>
  queryOptions({
    queryKey: reviewKeys.paper(slug, submissionId),
    queryFn: () => call(client.GET("/api/conferences/{slug}/review/papers/{submissionId}", { params: { path: { slug, submissionId } } })),
    retry: false,
  });

export const discussionQuery = (slug: string, submissionId: string) =>
  queryOptions({
    queryKey: reviewKeys.discussion(slug, submissionId),
    queryFn: () => call(client.GET("/api/conferences/{slug}/review/papers/{submissionId}/discussion", { params: { path: { slug, submissionId } } })),
  });

/** Invalidates everything review-related for the conference (overview, assignment data, papers). */
function useInvalidateReview(slug: string) {
  const qc = useQueryClient();
  return () => qc.invalidateQueries({ queryKey: reviewKeys.all(slug) });
}

export function useRemind(slug: string) {
  const invalidate = useInvalidateReview(slug);
  return useMutation({
    mutationFn: (assignmentId: string) => call(client.POST("/api/review-assignments/{assignmentId}/remind", { params: { path: { assignmentId } } })),
    onSuccess: invalidate,
  });
}

export function useAssign(slug: string) {
  const invalidate = useInvalidateReview(slug);
  return useMutation({
    mutationFn: (body: { submissionId: string; reviewerId: string; dueAt?: string | null }) =>
      call(client.POST("/api/conferences/{slug}/review/assignments", { params: { path: { slug } }, body })),
    onSuccess: invalidate,
    onError: invalidate, // e.g. "already assigned" means the page was stale
  });
}

export function useUnassign(slug: string) {
  const invalidate = useInvalidateReview(slug);
  return useMutation({
    mutationFn: ({ assignmentId, force }: { assignmentId: string; force?: boolean }) =>
      call(
        client.DELETE("/api/review-assignments/{assignmentId}/manage", {
          params: { path: { assignmentId }, query: force ? { force: true } : {} },
        }),
      ),
    onSuccess: invalidate,
  });
}

export function useUpdateDue(slug: string) {
  const invalidate = useInvalidateReview(slug);
  return useMutation({
    mutationFn: ({ assignmentId, dueAt }: { assignmentId: string; dueAt: string | null }) =>
      call(client.PATCH("/api/review-assignments/{assignmentId}/manage", { params: { path: { assignmentId } }, body: { dueAt } })),
    onSuccess: invalidate,
  });
}

export function useSetConflict(slug: string) {
  const invalidate = useInvalidateReview(slug);
  return useMutation({
    mutationFn: (body: { submissionId: string; userId: string; conflict: boolean; reason: string }) =>
      call(client.PUT("/api/conferences/{slug}/review/conflicts", { params: { path: { slug } }, body })),
    onSuccess: invalidate,
  });
}

export function useAutoAssign(slug: string) {
  const invalidate = useInvalidateReview(slug);
  return useMutation({
    mutationFn: (body: { dryRun: boolean; reviewersPerPaper?: number | null }) =>
      call(client.POST("/api/conferences/{slug}/review/auto-assign", { params: { path: { slug } }, body })),
    onSuccess: (data) => {
      if (data.created) invalidate();
    },
  });
}

export function usePostComment(slug: string, submissionId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: string) =>
      call(client.POST("/api/conferences/{slug}/review/papers/{submissionId}/discussion", { params: { path: { slug, submissionId } }, body: { body } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: reviewKeys.discussion(slug, submissionId) }),
  });
}

/** True when the error is the "review already submitted" conflict from DELETE .../manage or PUT conflicts. */
export function isReviewSubmittedError(e: unknown): boolean {
  return e instanceof ApiError && e.status === 409 && (e.code === "review_submitted" || /submitted/i.test(e.message));
}

export function errorText(e: unknown): string {
  if (e instanceof ApiError) return e.message;
  return "Network error. Please try again.";
}

/** URL builders (plain strings, so these screens do not depend on how routes are registered). */
export const reviewPaths = {
  overview: (slug: string) => `/conferences/${encodeURIComponent(slug)}/manage/reviews`,
  paper: (slug: string, submissionId: string) => `/conferences/${encodeURIComponent(slug)}/manage/reviews/${encodeURIComponent(submissionId)}`,
  assignments: (slug: string) => `/conferences/${encodeURIComponent(slug)}/manage/assignments`,
  submission: (submissionId: string) => `/submissions/${encodeURIComponent(submissionId)}`,
};

/** Reads one path parameter of the current route (non-strict). */
export function useRouteParam(name: string): string {
  const params = useParams({ strict: false }) as Record<string, string | undefined>;
  return params[name] ?? "";
}

export function useGo() {
  const navigate = useNavigate();
  return (to: string) => navigate({ to });
}

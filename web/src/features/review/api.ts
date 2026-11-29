import { queryOptions } from "@tanstack/react-query";
import { call, client, type Schemas } from "@/lib/api";

export type RevHome = Schemas["RevHome"];
export type RevAssignmentSummary = Schemas["RevAssignmentSummary"];
export type RevAssignmentStatus = Schemas["RevAssignmentStatus"];
export type RevReviewState = Schemas["RevReviewState"];
export type RevBidPaper = Schemas["RevBidPaper"];
export type RevPreference = Schemas["RevPreference"];
export type RevPaper = Schemas["RevPaper"];
export type RevWorkspace = Schemas["RevWorkspace"];
export type RevReview = Schemas["RevReview"];
export type RevReviewInput = Schemas["RevReviewInput"];
export type RevOtherReview = Schemas["RevOtherReview"];
export type RevComment = Schemas["RevComment"];
export type RevFile = Schemas["RevFile"];

/** Query keys for the reviewer feature (all under ["review", ...]). */
export const revKeys = {
  all: ["review"] as const,
  mine: ["review", "mine"] as const,
  home: (slug: string) => ["review", "home", slug] as const,
  papers: (slug: string) => ["review", "papers", slug] as const,
  workspace: (assignmentId: string) => ["review", "workspace", assignmentId] as const,
  discussion: (slug: string, submissionId: string) => ["review", "discussion", slug, submissionId] as const,
};

/** URL builders (plain strings, independent of how the lead registers the routes). */
export const revPaths = {
  home: (slug: string) => `/conferences/${encodeURIComponent(slug)}/review`,
  workspace: (assignmentId: string) => `/reviews/${encodeURIComponent(assignmentId)}`,
  conference: (slug: string) => `/conferences/${encodeURIComponent(slug)}`,
  manage: (slug: string) => `/conferences/${encodeURIComponent(slug)}/manage`,
  file: (assignmentId: string, fileId: string) =>
    `/api/review-assignments/${encodeURIComponent(assignmentId)}/files/${encodeURIComponent(fileId)}`,
};

export const myReviewsQuery = queryOptions({
  queryKey: revKeys.mine,
  queryFn: () => call(client.GET("/api/me/reviews")),
});

export const reviewerHomeQuery = (slug: string) =>
  queryOptions({
    queryKey: revKeys.home(slug),
    queryFn: () => call(client.GET("/api/conferences/{slug}/review/home", { params: { path: { slug } } })),
    retry: false,
  });

export const biddingPapersQuery = (slug: string) =>
  queryOptions({
    queryKey: revKeys.papers(slug),
    queryFn: () => call(client.GET("/api/conferences/{slug}/review/papers", { params: { path: { slug } } })),
    retry: false,
  });

export const workspaceQuery = (assignmentId: string) =>
  queryOptions({
    queryKey: revKeys.workspace(assignmentId),
    queryFn: () => call(client.GET("/api/review-assignments/{assignmentId}", { params: { path: { assignmentId } } })),
    retry: false,
  });

export const discussionQuery = (slug: string, submissionId: string) =>
  queryOptions({
    queryKey: revKeys.discussion(slug, submissionId),
    queryFn: () =>
      call(client.GET("/api/conferences/{slug}/review/papers/{submissionId}/discussion", { params: { path: { slug, submissionId } } })),
    retry: false,
  });

export function respondToAssignment(assignmentId: string, accept: boolean, reason: string) {
  return call(
    client.POST("/api/review-assignments/{assignmentId}/respond", {
      params: { path: { assignmentId } },
      body: { accept, reason },
    }),
  );
}

export function saveReview(assignmentId: string, body: RevReviewInput) {
  return call(client.PUT("/api/review-assignments/{assignmentId}/review", { params: { path: { assignmentId } }, body }));
}

export function setBid(slug: string, submissionId: string, preference: RevPreference | null) {
  return call(
    client.PUT("/api/conferences/{slug}/review/papers/{submissionId}/bid", {
      params: { path: { slug, submissionId } },
      body: { preference },
    }),
  );
}

export function declareConflict(slug: string, submissionId: string, conflict: boolean, reason: string) {
  return call(
    client.PUT("/api/conferences/{slug}/review/papers/{submissionId}/conflict", {
      params: { path: { slug, submissionId } },
      body: { conflict, reason },
    }),
  );
}

export function postComment(slug: string, submissionId: string, body: string) {
  return call(
    client.POST("/api/conferences/{slug}/review/papers/{submissionId}/discussion", {
      params: { path: { slug, submissionId } },
      body: { body },
    }),
  );
}

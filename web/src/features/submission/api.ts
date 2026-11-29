import { queryOptions } from "@tanstack/react-query";
import { ApiError, call, client, type Schemas } from "@/lib/api";

export type SubSettings = Schemas["SubSettings"];
export type SubInput = Schemas["SubInput"];
export type SubAuthorInput = Schemas["SubAuthorInput"];
export type SubDetail = Schemas["SubDetail"];
export type SubSummary = Schemas["SubSummary"];
export type SubFile = Schemas["SubFile"];
export type SubFileKind = Schemas["SubFileKind"];
export type SubStatus = Schemas["SubStatus"];

/** Query keys for the submission feature. */
export const subKeys = {
  settings: (slug: string) => ["conference", slug, "submission-settings"] as const,
  detail: (id: string) => ["submission", id] as const,
  mine: ["submissions", "mine"] as const,
  conference: (slug: string) => ["conference", slug, "submissions"] as const,
};

export const submissionSettingsQuery = (slug: string) =>
  queryOptions({
    queryKey: subKeys.settings(slug),
    queryFn: () => call(client.GET("/api/conferences/{slug}/submission-settings", { params: { path: { slug } } })),
    retry: false,
  });

export const submissionQuery = (id: string) =>
  queryOptions({
    queryKey: subKeys.detail(id),
    queryFn: () => call(client.GET("/api/submissions/{submissionId}", { params: { path: { submissionId: id } } })),
    retry: false,
  });

export const mySubmissionsQuery = queryOptions({
  queryKey: subKeys.mine,
  queryFn: () => call(client.GET("/api/me/submissions")),
});

export const conferenceSubmissionsQuery = (slug: string) =>
  queryOptions({
    queryKey: subKeys.conference(slug),
    queryFn: () => call(client.GET("/api/conferences/{slug}/submissions", { params: { path: { slug } } })),
  });

export const fileDownloadUrl = (submissionId: string, fileId: string) =>
  `/api/submissions/${encodeURIComponent(submissionId)}/files/${encodeURIComponent(fileId)}`;

// ---------------------------------------------------------------------------
// Multipart uploads (XMLHttpRequest so we can report progress).

function readCookie(name: string): string | undefined {
  return document.cookie
    .split("; ")
    .find((c) => c.startsWith(name + "="))
    ?.split("=")[1];
}

async function csrfToken(): Promise<string | undefined> {
  let token = readCookie("lc_csrf");
  if (!token) {
    await fetch("/api/health", { credentials: "same-origin" }); // server sets the cookie
    token = readCookie("lc_csrf");
  }
  return token;
}

/**
 * POSTs FormData with the CSRF header (same rules as lib/api.ts) and returns parsed JSON.
 * Non-2xx responses become ApiError; `onProgress` receives 0..1 while the body uploads.
 */
export async function postMultipart<T>(url: string, body: FormData, onProgress?: (fraction: number) => void): Promise<T> {
  const token = await csrfToken();
  return new Promise<T>((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open("POST", url);
    xhr.withCredentials = true;
    xhr.setRequestHeader("Accept", "application/json");
    if (token) xhr.setRequestHeader("X-CSRF-Token", token);
    if (onProgress) {
      xhr.upload.onprogress = (e) => {
        if (e.lengthComputable && e.total > 0) onProgress(e.loaded / e.total);
      };
    }
    xhr.onerror = () => reject(new TypeError("Network error"));
    xhr.onabort = () => reject(new TypeError("Upload aborted"));
    xhr.onload = () => {
      let json: unknown = null;
      try {
        json = xhr.responseText ? JSON.parse(xhr.responseText) : null;
      } catch {
        /* non-JSON body */
      }
      if (xhr.status >= 200 && xhr.status < 300) {
        resolve(json as T);
        return;
      }
      const e = (json as Schemas["ErrorResponse"] | null)?.error;
      const fallback = xhr.status === 413 ? "The file is too large." : `Request failed (${xhr.status})`;
      reject(new ApiError(xhr.status, e?.code ?? (xhr.status === 413 ? "file_too_large" : "error"), e?.message ?? fallback, e?.fields ?? {}));
    };
    xhr.send(body);
  });
}

export function createSubmission(slug: string, input: SubInput, paper: File, onProgress?: (f: number) => void) {
  const fd = new FormData();
  fd.append("data", JSON.stringify(input));
  fd.append("paper", paper, paper.name);
  return postMultipart<SubDetail>(`/api/conferences/${encodeURIComponent(slug)}/submissions`, fd, onProgress);
}

export function uploadSubmissionFile(submissionId: string, kind: SubFileKind, file: File, onProgress?: (f: number) => void) {
  const fd = new FormData();
  fd.append("kind", kind);
  fd.append("file", file, file.name);
  return postMultipart<SubFile>(`/api/submissions/${encodeURIComponent(submissionId)}/files`, fd, onProgress);
}

/** Detail (as loaded) -> the body expected by PUT /api/submissions/{id}. */
export function detailToInput(d: SubDetail): SubInput {
  return {
    title: d.title,
    abstract: d.abstract,
    keywords: d.keywords,
    trackId: d.track?.id ?? null,
    topicIds: d.topics.map((t) => t.id),
    authors: [...d.authors]
      .sort((a, b) => a.position - b.position)
      .map(({ firstName, lastName, email, affiliation, country, isCorresponding, isPresenter }) => ({
        firstName,
        lastName,
        email,
        affiliation,
        country,
        isCorresponding,
        isPresenter,
      })),
  };
}

// ---------------------------------------------------------------------------
// Outcome: reviews released to authors and issued documents.

export type RevAuthorReview = Schemas["RevAuthorReview"];
export type DocIssued = Schemas["DocIssued"];
export type DocKind = Schemas["DocKind"];

export const outcomeKeys = {
  reviews: (id: string) => ["submission", id, "reviews-for-authors"] as const,
  documents: (id: string) => ["submission", id, "documents"] as const,
};

export const reviewsForAuthorsQuery = (id: string) =>
  queryOptions({
    queryKey: outcomeKeys.reviews(id),
    queryFn: () => call(client.GET("/api/submissions/{submissionId}/reviews-for-authors", { params: { path: { submissionId: id } } })),
    retry: false,
  });

export const submissionDocumentsQuery = (id: string) =>
  queryOptions({
    queryKey: outcomeKeys.documents(id),
    queryFn: () => call(client.GET("/api/submissions/{submissionId}/documents", { params: { path: { submissionId: id } } })),
    retry: false,
  });

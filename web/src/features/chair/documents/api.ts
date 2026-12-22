import { queryOptions } from "@tanstack/react-query";
import { ApiError, call, client, type Schemas } from "@/lib/api";

export type DocKind = Schemas["DocKind"];
export type DocTemplate = Schemas["DocTemplate"];
export type DocTemplateInput = Schemas["DocTemplateInput"];
export type DocPlaceholder = Schemas["DocPlaceholder"];
export type DocIssued = Schemas["DocIssued"];
export type DocAsset = "background" | "signature";

export const KIND_LABELS: Record<DocKind, string> = {
  acceptance_letter: "Acceptance letter",
  certificate: "Certificate",
  committee_certificate: "Committee certificate",
  conference_statement: "Conference statement",
};

/** Query keys (all under ["conference", slug, "documents"]). */
export const docKeys = {
  all: (slug: string) => ["conference", slug, "documents"] as const,
  templates: (slug: string) => ["conference", slug, "documents", "templates"] as const,
  issued: (slug: string, kind: DocKind | "") => ["conference", slug, "documents", "issued", kind] as const,
};

export const templatesQuery = (slug: string) =>
  queryOptions({
    queryKey: docKeys.templates(slug),
    queryFn: () => call(client.GET("/api/conferences/{slug}/document-templates", { params: { path: { slug } } })),
  });

export const issuedQuery = (slug: string, kind: DocKind | "") =>
  queryOptions({
    queryKey: docKeys.issued(slug, kind),
    queryFn: () =>
      call(client.GET("/api/conferences/{slug}/documents", { params: { path: { slug }, query: kind ? { kind } : {} } })),
  });

/* ---------- raw fetch helpers (multipart and binary responses) ---------- */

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

/** Turns a non-2xx Response into an ApiError (reads the JSON error body when there is one). */
async function toApiError(res: Response): Promise<ApiError> {
  let body: Schemas["ErrorResponse"] | null = null;
  try {
    body = (await res.json()) as Schemas["ErrorResponse"];
  } catch {
    /* non-JSON body */
  }
  const e = body?.error;
  const fallback = res.status === 413 ? "The file is too large." : `Request failed (${res.status})`;
  return new ApiError(res.status, e?.code ?? (res.status === 413 ? "file_too_large" : "error"), e?.message ?? fallback, e?.fields ?? {});
}

/** fetch with credentials and (for unsafe methods) the CSRF header; throws ApiError on non-2xx. */
async function request(url: string, init: RequestInit = {}): Promise<Response> {
  const method = (init.method ?? "GET").toUpperCase();
  const headers = new Headers(init.headers);
  if (!["GET", "HEAD", "OPTIONS"].includes(method)) {
    const token = await csrfToken();
    if (token) headers.set("X-CSRF-Token", token);
  }
  const res = await fetch(url, { ...init, method, headers, credentials: "same-origin" });
  if (!res.ok) throw await toApiError(res);
  return res;
}

const base = (slug: string, kind: DocKind) =>
  `/api/conferences/${encodeURIComponent(slug)}/document-templates/${encodeURIComponent(kind)}`;

/** Renders the (unsaved) template with sample data; returns the PDF. */
export async function previewTemplate(slug: string, kind: DocKind, body: DocTemplateInput): Promise<Blob> {
  const res = await request(`${base(slug, kind)}/preview`, {
    method: "POST",
    headers: { "Content-Type": "application/json", Accept: "application/pdf, application/json" },
    body: JSON.stringify(body),
  });
  return res.blob();
}

export async function fetchAsset(slug: string, kind: DocKind, asset: DocAsset): Promise<Blob> {
  const res = await request(`${base(slug, kind)}/assets/${asset}`, { headers: { Accept: "image/*, application/json" } });
  return res.blob();
}

export async function uploadAsset(slug: string, kind: DocKind, asset: DocAsset, file: File): Promise<void> {
  const fd = new FormData();
  fd.append("file", file, file.name);
  await request(`${base(slug, kind)}/assets/${asset}`, { method: "PUT", headers: { Accept: "application/json" }, body: fd });
}

export async function deleteAsset(slug: string, kind: DocKind, asset: DocAsset): Promise<void> {
  await request(`${base(slug, kind)}/assets/${asset}`, { method: "DELETE", headers: { Accept: "application/json" } });
}

/** User-facing message for any error, with friendlier text for PDF rendering being unavailable. */
export function errorText(e: unknown): string {
  if (e instanceof ApiError) {
    if (e.status === 503 || e.code === "pdf_unavailable")
      return "PDF rendering is not available right now (the PDF service is not reachable). Please try again later or ask the site administrator.";
    return e.message;
  }
  return "Network error. Please try again.";
}

/** Placeholder as it should be typed into a template: `{{.Name}}`. */
export function placeholderToken(name: string): string {
  const n = name.trim();
  if (n.startsWith("{{")) return n;
  return `{{.${n.replace(/^\./, "")}}}`;
}

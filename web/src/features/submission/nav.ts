import { useNavigate, useParams } from "@tanstack/react-router";

/**
 * URL builders for the submission screens. They return plain strings (TanStack Router accepts
 * string `to` values), so these screens do not depend on how the routes are registered.
 */
export const subPaths = {
  submit: (slug: string) => `/conferences/${encodeURIComponent(slug)}/submit`,
  detail: (id: string) => `/submissions/${encodeURIComponent(id)}`,
  edit: (id: string) => `/submissions/${encodeURIComponent(id)}/edit`,
  conference: (slug: string) => `/conferences/${encodeURIComponent(slug)}`,
  chairList: (slug: string) => `/conferences/${encodeURIComponent(slug)}/manage/submissions`,
};

/** Reads one path parameter of the current route (non-strict, works from any route). */
export function useRouteParam(name: string): string {
  const params = useParams({ strict: false }) as Record<string, string | undefined>;
  return params[name] ?? "";
}

/** Navigate to a plain path string. */
export function useGo() {
  const navigate = useNavigate();
  return (to: string, opts: { replace?: boolean } = {}) => navigate({ to, replace: opts.replace });
}

// One-shot banners carried across a navigation (e.g. "Submission #12 received").
const flashes = new Map<string, string>();

export function setFlash(key: string, message: string) {
  flashes.set(key, message);
}

export function peekFlash(key: string): string | null {
  return flashes.get(key) ?? null;
}

export function clearFlash(key: string) {
  flashes.delete(key);
}

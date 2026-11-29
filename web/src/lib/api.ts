import createClient, { type Middleware } from "openapi-fetch";
import type { components, paths } from "./api.gen";

export type Schemas = components["schemas"];
export type Me = Schemas["Me"];

/** Error thrown for any non-2xx API response. `fields` maps form field names to messages. */
export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
    public fields: Record<string, string> = {},
  ) {
    super(message);
  }
}

function readCookie(name: string): string | undefined {
  return document.cookie
    .split("; ")
    .find((c) => c.startsWith(name + "="))
    ?.split("=")[1];
}

const csrf: Middleware = {
  async onRequest({ request }) {
    if (!["GET", "HEAD", "OPTIONS"].includes(request.method)) {
      let token = readCookie("lc_csrf");
      if (!token) {
        await fetch("/api/health", { credentials: "same-origin" }); // server sets the cookie
        token = readCookie("lc_csrf");
      }
      if (token) request.headers.set("X-CSRF-Token", token);
    }
    return request;
  },
};

export const client = createClient<paths>({ baseUrl: "", credentials: "same-origin" });
client.use(csrf);

/** Unwraps an openapi-fetch result, throwing ApiError on failure. */
export async function call<T>(p: Promise<{ data?: T; error?: unknown; response: Response }>): Promise<T> {
  const { data, error, response } = await p;
  if (!response.ok) {
    const e = (error as Schemas["ErrorResponse"] | undefined)?.error;
    throw new ApiError(response.status, e?.code ?? "error", e?.message ?? `Request failed (${response.status})`, e?.fields ?? {});
  }
  return data as T;
}

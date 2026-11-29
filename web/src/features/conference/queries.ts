import { queryOptions } from "@tanstack/react-query";
import { call, client } from "@/lib/api";

/** Query keys. Everything about one conference lives under ["conference", slug]. */
export const keys = {
  publicList: ["conferences"] as const,
  mine: ["my-conferences"] as const,
  myRequests: ["my-conference-requests"] as const,
  conference: (slug: string) => ["conference", slug] as const,
  settings: (slug: string) => ["conference", slug, "settings"] as const,
  committee: (slug: string) => ["conference", slug, "committee"] as const,
  adminRequests: ["admin", "conference-requests"] as const,
  adminSeries: ["admin", "series"] as const,
  invitation: (token: string) => ["invitation", token] as const,
};

export const publicConferencesQuery = queryOptions({
  queryKey: keys.publicList,
  queryFn: () => call(client.GET("/api/conferences")),
});

export const myConferencesQuery = queryOptions({
  queryKey: keys.mine,
  queryFn: () => call(client.GET("/api/me/conferences")),
});

export const myRequestsQuery = queryOptions({
  queryKey: keys.myRequests,
  queryFn: () => call(client.GET("/api/conference-requests/mine")),
});

export const conferenceQuery = (slug: string) =>
  queryOptions({
    queryKey: keys.conference(slug),
    queryFn: () => call(client.GET("/api/conferences/{slug}", { params: { path: { slug } } })),
    retry: false,
  });

export const settingsQuery = (slug: string) =>
  queryOptions({
    queryKey: keys.settings(slug),
    queryFn: () => call(client.GET("/api/conferences/{slug}/settings", { params: { path: { slug } } })),
    retry: false,
  });

export const committeeQuery = (slug: string) =>
  queryOptions({
    queryKey: keys.committee(slug),
    queryFn: () => call(client.GET("/api/conferences/{slug}/members", { params: { path: { slug } } })),
  });

import { queryOptions, useQuery, useQueryClient } from "@tanstack/react-query";
import { ApiError, call, client, type Me } from "./api";

/** The signed-in user, or null. Never throws for "not signed in". */
export const meQuery = queryOptions({
  queryKey: ["me"],
  queryFn: async (): Promise<Me | null> => {
    try {
      return await call(client.GET("/api/auth/me"));
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) return null;
      throw e;
    }
  },
  staleTime: 60_000,
});

export function useMe() {
  return useQuery(meQuery).data ?? null;
}

export function useSetMe() {
  const qc = useQueryClient();
  return (me: Me | null) => qc.setQueryData(meQuery.queryKey, me);
}

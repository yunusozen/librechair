import { useState } from "react";
import { Link } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { Users } from "lucide-react";
import { call, client } from "@/lib/api";
import { formatTimestamp } from "@/lib/dates";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { EmptyState } from "@/components/ui/empty-state";
import { Field } from "@/components/ui/field";
import { PageHeader } from "@/components/ui/page-header";
import { PageSpinner } from "@/components/ui/spinner";
import { QueryError } from "@/features/conference/components";

export function UsersPage() {
  const [input, setInput] = useState("");
  const [search, setSearch] = useState("");
  const [page, setPage] = useState(1);
  const q = useQuery({
    queryKey: ["admin-users", search, page],
    queryFn: () => call(client.GET("/api/admin/users", { params: { query: { q: search, page } } })),
  });
  return (
    <div className="space-y-6">
      <PageHeader eyebrow="Site administration" title="User directory" description="Browse registered accounts across the site." />
      <Link to="/admin/requests" className="inline-block text-sm font-medium text-brand hover:underline">← Conference requests</Link>
      <form className="flex flex-wrap items-end gap-3" onSubmit={(e) => { e.preventDefault(); setSearch(input.trim()); setPage(1); }}>
        <Field label="Search users" placeholder="Name, email, institution or country" value={input} maxLength={200} onChange={(e) => setInput(e.target.value)} className="w-full sm:max-w-md" />
        <Button type="submit">Search</Button>
      </form>
      {q.isPending ? <PageSpinner /> : q.isError ? <QueryError error={q.error} /> : q.data.users.length === 0 ? (
        <EmptyState icon={<Users />} title="No users found">Try a different search.</EmptyState>
      ) : (
        <Card className="divide-y divide-line">
          {q.data.users.map((u) => (
            <div key={u.id} className="flex flex-wrap justify-between gap-3 px-5 py-4">
              <div className="min-w-0">
                <p className="font-medium">{[u.title, u.firstName, u.lastName].filter(Boolean).join(" ")}</p>
                <a className="break-all text-sm text-brand hover:underline" href={`mailto:${u.email}`}>{u.email}</a>
                <p className="mt-1 text-sm text-muted">{[u.affiliation, u.country].filter(Boolean).join(" · ") || "No affiliation or country"}</p>
              </div>
              <div className="space-y-1 text-sm text-muted sm:text-right">
                <div className="flex flex-wrap gap-1 sm:justify-end">
                  {u.isSiteAdmin && <Badge tone="accent">Site admin</Badge>}
                  <Badge tone={u.emailVerified ? "success" : "accent"}>{u.emailVerified ? "Email verified" : "Email unverified"}</Badge>
                  {!u.isActive && <Badge tone="danger">Inactive</Badge>}
                </div>
                <p>Joined {formatTimestamp(u.createdAt)}</p>
                <p>Last sign-in: {u.lastLoginAt ? formatTimestamp(u.lastLoginAt) : "Never"}</p>
              </div>
            </div>
          ))}
        </Card>
      )}
      <div className="flex items-center gap-3">
        <Button variant="secondary" disabled={page === 1 || q.isFetching} onClick={() => setPage(page - 1)}>Previous</Button>
        <span className="text-sm text-muted">Page {page}</span>
        <Button variant="secondary" disabled={!q.data?.hasMore || q.isFetching} onClick={() => setPage(page + 1)}>Next</Button>
      </div>
    </div>
  );
}

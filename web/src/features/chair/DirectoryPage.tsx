import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Users } from "lucide-react";
import { call, client } from "@/lib/api";
import { Badge } from "@/components/ui/badge";
import { Card } from "@/components/ui/card";
import { EmptyState } from "@/components/ui/empty-state";
import { Field } from "@/components/ui/field";
import { SectionHeading } from "@/components/ui/page-header";
import { PageSpinner } from "@/components/ui/spinner";
import { QueryError } from "@/features/conference/components";
import { useManagedSlug } from "./ManageLayout";

const roleLabels = { chair: "Chair", reviewer: "Reviewer", submitter: "Submitter", author: "Author" };

export function DirectoryPage() {
  const slug = useManagedSlug();
  const [search, setSearch] = useState("");
  const q = useQuery({ queryKey: ["conference-directory", slug], queryFn: () => call(client.GET("/api/conferences/{slug}/directory", { params: { path: { slug } } })) });
  const rows = useMemo(() => {
    const term = search.trim().toLocaleLowerCase();
    return (q.data ?? []).filter((u) => [u.firstName, u.lastName, `${u.firstName} ${u.lastName}`, u.email, u.affiliation].some((v) => v.toLocaleLowerCase().includes(term)));
  }, [q.data, search]);
  if (q.isPending) return <PageSpinner />;
  if (q.isError) return <QueryError error={q.error} />;
  return (
    <div className="space-y-5">
      <SectionHeading title="User directory" description="Registered users linked to this conference through its committee or submissions." />
      <Field label="Search users" placeholder="Name, email or institution" value={search} onChange={(e) => setSearch(e.target.value)} className="max-w-md" />
      <p className="text-sm text-muted">{rows.length} {rows.length === 1 ? "user" : "users"}</p>
      {rows.length === 0 ? <EmptyState icon={<Users />} title="No users found">{search ? "Try a different search." : "Users appear when they are added to the committee or linked to a submission."}</EmptyState> : (
        <Card className="divide-y divide-line">
          {rows.map((u) => <div key={u.id} className="flex flex-wrap items-start justify-between gap-3 px-5 py-4">
            <div className="min-w-0"><p className="font-medium">{[u.title, u.firstName, u.lastName].filter(Boolean).join(" ")}</p>
              <a href={`mailto:${u.email}`} className="break-all text-sm text-brand hover:underline">{u.email}</a>
              {u.affiliation && <p className="mt-1 text-sm text-muted">{u.affiliation}</p>}
            </div>
            <div className="flex flex-wrap gap-1">{u.roles.map((role) => <Badge key={role} tone="accent">{roleLabels[role]}</Badge>)}</div>
          </div>)}
        </Card>
      )}
    </div>
  );
}

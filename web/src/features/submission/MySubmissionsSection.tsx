import { Link } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { FileText } from "lucide-react";
import { formatTimestamp } from "@/lib/dates";
import { Card } from "@/components/ui/card";
import { EmptyState } from "@/components/ui/empty-state";
import { buttonClass } from "@/components/ui/link-button";
import { QueryError } from "@/features/conference/components";
import { mySubmissionsQuery } from "./api";
import { SubStatusBadge } from "./components";
import { subPaths } from "./nav";

/** "My submissions" block for the home dashboard. */
export function MySubmissionsSection() {
  const q = useQuery(mySubmissionsQuery);
  return (
    <section className="space-y-4">
      <h2 className="text-2xl font-semibold">My submissions</h2>
      {q.isPending ? (
        <p className="text-sm text-muted">Loading…</p>
      ) : q.isError ? (
        <QueryError error={q.error} />
      ) : q.data.length === 0 ? (
        <EmptyState
          icon={<FileText />}
          title="No submissions yet"
          action={
            <Link to="/conferences" className={buttonClass("secondary")}>
              Browse open calls
            </Link>
          }
        >
          Papers you submit, or where you are listed as an author, will appear here.
        </EmptyState>
      ) : (
        <Card className="divide-y divide-line">
          {q.data.map((s) => (
            <div key={s.id} className="relative flex flex-col gap-2 px-4 py-4 hover:bg-paper/60 sm:flex-row sm:items-center sm:justify-between sm:px-5">
              <div className="min-w-0">
                <p className="text-sm">
                  <span className="font-serif font-semibold tracking-wide text-accent">{s.conferenceAcronym}</span>
                  <span className="text-muted"> · #{s.number}</span>
                </p>
                <Link to={subPaths.detail(s.id)} className="mt-0.5 block break-words font-medium after:absolute after:inset-0 hover:text-brand">
                  {s.title}
                </Link>
                <p className="mt-0.5 truncate text-sm text-muted">{s.authorNames}</p>
              </div>
              <div className="flex shrink-0 items-center gap-3 sm:flex-col sm:items-end sm:gap-1">
                <SubStatusBadge status={s.status} />
                <span className="text-xs text-muted">Updated {formatTimestamp(s.updatedAt)}</span>
              </div>
            </div>
          ))}
        </Card>
      )}
    </section>
  );
}

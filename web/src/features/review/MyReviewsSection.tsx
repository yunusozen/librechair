import { Link } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { ClipboardList } from "lucide-react";
import { Card } from "@/components/ui/card";
import { buttonClass } from "@/components/ui/link-button";
import { QueryError } from "@/features/conference/components";
import { myReviewsQuery, revPaths, type RevAssignmentSummary } from "./api";
import { AssignmentStatusBadge, ReviewStateBadge, dueInfo } from "./components";

const MAX_ROWS = 6;

const isOpen = (a: RevAssignmentSummary) => a.status !== "declined" && a.reviewStatus !== "submitted";

/** "My reviews" block for the home dashboard; renders nothing without assignments. */
export function MyReviewsSection() {
  const q = useQuery(myReviewsQuery);
  if (q.isPending) return null;
  if (q.isError) {
    return (
      <section className="space-y-4">
        <h2 className="text-2xl font-semibold">My reviews</h2>
        <QueryError error={q.error} />
      </section>
    );
  }
  const all = q.data;
  if (all.length === 0) return null;

  const open = all.filter(isOpen); // the API returns most urgent first
  const conferences = [...new Map(all.map((a) => [a.conferenceSlug, a.conferenceAcronym])).entries()];

  return (
    <section className="space-y-4">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <h2 className="text-2xl font-semibold">My reviews</h2>
        <div className="flex flex-wrap gap-2">
          {conferences.map(([slug, acronym]) => (
            <Link key={slug} to={revPaths.home(slug)} className={buttonClass("secondary", "h-9 px-3")}>
              <ClipboardList className="size-4" aria-hidden /> {acronym} reviewer area
            </Link>
          ))}
        </div>
      </div>
      {open.length === 0 ? (
        <p className="rounded-xl border border-dashed border-line px-5 py-6 text-center text-sm text-muted">
          All your reviews are submitted. Thank you!
        </p>
      ) : (
        <Card className="divide-y divide-line">
          {open.slice(0, MAX_ROWS).map((a) => {
            const due = dueInfo(a.dueAt, false);
            return (
              <div key={a.id} className="relative flex flex-col gap-2 px-4 py-4 hover:bg-paper/60 sm:flex-row sm:items-center sm:justify-between sm:px-5">
                <div className="min-w-0">
                  <p className="text-sm">
                    <span className="font-serif font-semibold tracking-wide text-accent">{a.conferenceAcronym}</span>
                    <span className="text-muted"> · #{a.number}</span>
                  </p>
                  <Link to={revPaths.workspace(a.id)} className="mt-0.5 block break-words font-medium after:absolute after:inset-0 hover:text-brand">
                    {a.title}
                  </Link>
                </div>
                <div className="flex shrink-0 flex-wrap items-center gap-2 sm:flex-col sm:items-end sm:gap-1">
                  {a.status === "pending" ? <AssignmentStatusBadge status={a.status} /> : <ReviewStateBadge state={a.reviewStatus} />}
                  {due && (
                    <span className={due.tone === "overdue" ? "text-xs font-medium text-danger" : due.tone === "soon" ? "text-xs font-medium text-[#8a6320]" : "text-xs text-muted"}>
                      {due.text}
                    </span>
                  )}
                </div>
              </div>
            );
          })}
          {open.length > MAX_ROWS && <p className="px-5 py-3 text-sm text-muted">and {open.length - MAX_ROWS} more — open the reviewer area to see all.</p>}
        </Card>
      )}
    </section>
  );
}

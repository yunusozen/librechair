import { useMemo, useState } from "react";
import { Link } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { AlertTriangle, ClipboardList, ShieldAlert } from "lucide-react";
import { formatInstant } from "@/lib/dates";
import { cn } from "@/lib/cn";
import { Card } from "@/components/ui/card";
import { EmptyState } from "@/components/ui/empty-state";
import { SectionHeading } from "@/components/ui/page-header";
import { PageSpinner } from "@/components/ui/spinner";
import { Tabs } from "@/components/ui/tabs";
import { buttonClass } from "@/components/ui/link-button";
import { QueryError } from "@/features/conference/components";
import { useManagedSlug } from "./ManageLayout";
import { errorText, overviewQuery, reviewPaths, useGo, useRemind, type RevOverviewRow, type RevReviewerChip } from "./review/api";
import { ChipLegend, Progress, RemindChipButton, ReviewerChip, SearchBox, SortSelect, StatTile, canRemind, useToast } from "./review/components";
import { CONTROVERSIAL_SPREAD, formatScore } from "./review/labels";

type Filter = "all" | "missing" | "overdue" | "complete" | "controversial";
type Sort = "number" | "average" | "spread" | "progress";

const FILTER_LABELS: Record<Filter, string> = {
  all: "All",
  missing: "Missing reviewers",
  overdue: "Overdue",
  complete: "Complete",
  controversial: "Controversial",
};

const SORTS: { value: Sort; label: string }[] = [
  { value: "number", label: "Number" },
  { value: "average", label: "Average score" },
  { value: "spread", label: "Spread" },
  { value: "progress", label: "Progress" },
];

function activeReviewers(r: RevOverviewRow) {
  return r.reviewers.filter((c) => c.status !== "declined").length;
}
const isMissing = (r: RevOverviewRow) => activeReviewers(r) < r.targetCount;
const isOverdue = (r: RevOverviewRow) => r.reviewers.some((c) => c.overdue && canRemind(c));
const isComplete = (r: RevOverviewRow) => r.targetCount > 0 && r.submittedCount >= r.targetCount;
const isControversial = (r: RevOverviewRow) => (r.scoreSpread ?? 0) >= CONTROVERSIAL_SPREAD;

const matches: Record<Filter, (r: RevOverviewRow) => boolean> = {
  all: () => true,
  missing: isMissing,
  overdue: isOverdue,
  complete: isComplete,
  controversial: isControversial,
};

/** /conferences/$slug/manage/reviews */
export function ReviewsOverviewPage() {
  const slug = useManagedSlug();
  const q = useQuery(overviewQuery(slug));
  const [filter, setFilter] = useState<Filter>("all");
  const [sort, setSort] = useState<Sort>("number");
  const [search, setSearch] = useState("");
  const remind = useRemind(slug);
  const toast = useToast();

  const counts = useMemo(() => {
    const c: Record<Filter, number> = { all: 0, missing: 0, overdue: 0, complete: 0, controversial: 0 };
    for (const r of q.data?.rows ?? []) for (const f of Object.keys(c) as Filter[]) if (matches[f](r)) c[f]++;
    return c;
  }, [q.data]);

  const rows = useMemo(() => {
    const needle = search.trim().toLowerCase();
    const num = needle.replace(/^#/, "");
    const list = (q.data?.rows ?? []).filter(
      (r) =>
        matches[filter](r) &&
        (!needle || r.title.toLowerCase().includes(needle) || String(r.number) === num || r.reviewers.some((c) => c.name.toLowerCase().includes(needle))),
    );
    const nullLast = (v: number | null | undefined, desc: boolean) => (v === null || v === undefined ? Number.NEGATIVE_INFINITY : desc ? v : -v);
    const cmp: Record<Sort, (a: RevOverviewRow, b: RevOverviewRow) => number> = {
      number: (a, b) => a.number - b.number,
      average: (a, b) => nullLast(b.averageScore, true) - nullLast(a.averageScore, true) || a.number - b.number,
      spread: (a, b) => nullLast(b.scoreSpread, true) - nullLast(a.scoreSpread, true) || a.number - b.number,
      progress: (a, b) => a.submittedCount / Math.max(1, a.targetCount) - b.submittedCount / Math.max(1, b.targetCount) || a.number - b.number,
    };
    return [...list].sort(cmp[sort]);
  }, [q.data, filter, sort, search]);

  if (q.isPending) return <PageSpinner />;
  if (q.isError) return <QueryError error={q.error} />;
  const o = q.data;
  const tz = o.timezone;

  const onRemind = (c: RevReviewerChip) =>
    remind.mutate(c.assignmentId, {
      onSuccess: () => toast.show(`Reminder sent to ${c.name}.`),
      onError: (e) => toast.show(`Could not remind ${c.name}: ${errorText(e)}`, "error"),
    });
  const remindingId = remind.isPending ? remind.variables : undefined;

  return (
    <div className="space-y-5">
      <SectionHeading
        title="Reviews"
        description={
          <>
            Review deadline: <span className="font-medium text-ink">{formatInstant(o.reviewDeadline, tz)}</span>. Target: {o.reviewersPerPaper}{" "}
            {o.reviewersPerPaper === 1 ? "reviewer" : "reviewers"} per paper.
          </>
        }
      />
      <dl className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5">
        <StatTile label="Papers" value={o.totals.papers} />
        <StatTile label="Fully assigned" value={o.totals.fullyAssigned} hint={o.totals.papers ? `of ${o.totals.papers}` : undefined} tone={o.totals.papers > 0 && o.totals.fullyAssigned === o.totals.papers ? "success" : undefined} />
        <StatTile label="Assignments" value={o.totals.assignments} />
        <StatTile label="Submitted reviews" value={o.totals.submittedReviews} hint={o.totals.assignments ? `${Math.round((o.totals.submittedReviews / o.totals.assignments) * 100)}% of assignments` : undefined} />
        <StatTile label="Overdue" value={o.totals.overdue} tone={o.totals.overdue > 0 ? "danger" : undefined} />
      </dl>

      {o.rows.length === 0 ? (
        <EmptyState icon={<ClipboardList />} title="No papers to review" action={<Link to={reviewPaths.assignments(slug)} className={buttonClass("secondary")}>Go to assignments</Link>}>
          Active submissions appear here once they are submitted. Assign reviewers on the assignments page.
        </EmptyState>
      ) : (
        <>
          <SearchBox value={search} onChange={setSearch} placeholder="Search by title, number or reviewer" label="Search papers" />
          <Tabs
            label="Filter papers"
            value={filter}
            onChange={setFilter}
            items={(Object.keys(FILTER_LABELS) as Filter[]).map((f) => ({ value: f, label: FILTER_LABELS[f], count: counts[f] }))}
          />
          <div className="flex flex-wrap items-center justify-between gap-3">
            <ChipLegend />
            <SortSelect id="reviews-sort" value={sort} onChange={setSort} options={SORTS} />
          </div>
          {rows.length === 0 ? (
            <p className="py-8 text-center text-sm text-muted">No papers match.</p>
          ) : (
            <>
              <p className="text-sm text-muted" aria-live="polite">
                Showing {rows.length} of {o.rows.length}
              </p>
              <DesktopTable rows={rows} slug={slug} tz={tz} onRemind={onRemind} remindingId={remindingId} />
              <MobileCards rows={rows} slug={slug} tz={tz} onRemind={onRemind} remindingId={remindingId} />
            </>
          )}
        </>
      )}
      {toast.node}
    </div>
  );
}

interface ListProps {
  rows: RevOverviewRow[];
  slug: string;
  tz: string;
  onRemind: (c: RevReviewerChip) => void;
  remindingId?: string;
}

function Chips({ row, tz, onRemind, remindingId }: { row: RevOverviewRow; tz: string; onRemind: (c: RevReviewerChip) => void; remindingId?: string }) {
  const missing = Math.max(0, row.targetCount - activeReviewers(row));
  return (
    <ul className="flex flex-wrap gap-1.5" aria-label={`Reviewers of paper ${row.number}`}>
      {row.reviewers.map((c) => (
        <li key={c.assignmentId} className="max-w-full">
          <ReviewerChip chip={c} tz={tz} actions={canRemind(c) ? <RemindChipButton chip={c} onRemind={onRemind} busy={remindingId === c.assignmentId} /> : undefined} />
        </li>
      ))}
      {missing > 0 && (
        <li className="rounded-full border border-dashed border-accent/50 px-2 py-0.5 text-xs font-medium text-[#8a6320]">
          {missing} missing
        </li>
      )}
    </ul>
  );
}

function Spread({ row }: { row: RevOverviewRow }) {
  if (row.scoreSpread === null || row.scoreSpread === undefined) return <span className="text-muted">—</span>;
  const hot = isControversial(row);
  return (
    <span className={cn("inline-flex items-center gap-1 tabular-nums", hot && "font-medium text-danger")}>
      {row.scoreSpread}
      {hot && (
        <span className="inline-flex items-center gap-0.5 rounded-full bg-danger-soft px-1.5 text-xs">
          <AlertTriangle className="size-3" aria-hidden /> controversial
        </span>
      )}
    </span>
  );
}

function Conflicts({ n }: { n: number }) {
  return n > 0 ? (
    <span className="inline-flex items-center gap-1 tabular-nums text-[#8a6320]" title={`${n} conflicts of interest`}>
      <ShieldAlert className="size-3.5" aria-hidden /> {n}
      <span className="sr-only">{n === 1 ? "conflict" : "conflicts"}</span>
    </span>
  ) : (
    <span className="text-muted">0</span>
  );
}

function DesktopTable({ rows, slug, tz, onRemind, remindingId }: ListProps) {
  const go = useGo();
  return (
    <Card className="hidden overflow-x-auto xl:block">
      <table className="w-full text-left text-sm">
        <thead className="border-b border-line bg-paper/60 text-xs uppercase tracking-wide text-muted">
          <tr>
            <th scope="col" className="px-4 py-2.5 font-medium">#</th>
            <th scope="col" className="px-4 py-2.5 font-medium">Title</th>
            <th scope="col" className="px-4 py-2.5 font-medium">Reviewers</th>
            <th scope="col" className="px-4 py-2.5 font-medium">Progress</th>
            <th scope="col" className="px-4 py-2.5 font-medium">Avg</th>
            <th scope="col" className="px-4 py-2.5 font-medium">Weighted</th>
            <th scope="col" className="px-4 py-2.5 font-medium">Spread</th>
            <th scope="col" className="px-4 py-2.5 font-medium">Conflicts</th>
          </tr>
        </thead>
        <tbody className="divide-y divide-line">
          {rows.map((r) => (
            <tr key={r.submissionId} className="cursor-pointer align-top hover:bg-paper/60" onClick={() => go(reviewPaths.paper(slug, r.submissionId))}>
              <td className="px-4 py-3 font-medium tabular-nums text-muted">{r.number}</td>
              <td className="min-w-56 px-4 py-3">
                <Link to={reviewPaths.paper(slug, r.submissionId)} onClick={(e) => e.stopPropagation()} className="font-medium hover:text-brand hover:underline">
                  {r.title}
                </Link>
              </td>
              <td className="min-w-56 px-4 py-3">
                <Chips row={r} tz={tz} onRemind={onRemind} remindingId={remindingId} />
              </td>
              <td className="px-4 py-3">
                <Progress done={r.submittedCount} target={r.targetCount} />
              </td>
              <td className="whitespace-nowrap px-4 py-3 tabular-nums">{formatScore(r.averageScore)}</td>
              <td className="whitespace-nowrap px-4 py-3 tabular-nums">{formatScore(r.weightedScore)}</td>
              <td className="whitespace-nowrap px-4 py-3">
                <Spread row={r} />
              </td>
              <td className="px-4 py-3">
                <Conflicts n={r.conflictCount} />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </Card>
  );
}

function MobileCards({ rows, slug, tz, onRemind, remindingId }: ListProps) {
  return (
    <ul className="space-y-3 xl:hidden">
      {rows.map((r) => (
        <li key={r.submissionId}>
          <Card className="relative p-4">
            <span className="text-sm font-medium tabular-nums text-muted">#{r.number}</span>
            <Link to={reviewPaths.paper(slug, r.submissionId)} className="mt-0.5 block break-words font-medium after:absolute after:inset-0 hover:text-brand">
              {r.title}
            </Link>
            <div className="mt-2">
              <Chips row={r} tz={tz} onRemind={onRemind} remindingId={remindingId} />
            </div>
            <div className="mt-3 grid grid-cols-2 gap-x-4 gap-y-2 text-sm sm:grid-cols-4">
              <Progress done={r.submittedCount} target={r.targetCount} className="col-span-2 sm:col-span-1" />
              <div>
                <span className="block text-xs text-muted">Avg / weighted</span>
                <span className="tabular-nums">
                  {formatScore(r.averageScore)} / {formatScore(r.weightedScore)}
                </span>
              </div>
              <div>
                <span className="block text-xs text-muted">Spread</span>
                <Spread row={r} />
              </div>
              <div>
                <span className="block text-xs text-muted">Conflicts</span>
                <Conflicts n={r.conflictCount} />
              </div>
            </div>
          </Card>
        </li>
      ))}
    </ul>
  );
}

import { useMemo, useState } from "react";
import { Link } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { Check, FileCheck2, FileX2, Inbox, Search, TriangleAlert } from "lucide-react";
import { formatDay, formatInstant } from "@/lib/dates";
import { Card } from "@/components/ui/card";
import { EmptyState } from "@/components/ui/empty-state";
import { SectionHeading } from "@/components/ui/page-header";
import { PageSpinner } from "@/components/ui/spinner";
import { Tabs } from "@/components/ui/tabs";
import { QueryError } from "@/features/conference/components";
import { useManaged, useManagedSlug } from "@/features/chair/ManageLayout";
import { conferenceSubmissionsQuery, type SubStatus, type SubSummary } from "./api";
import { SUB_STATUS_LABELS, SubStatusBadge } from "./components";
import { subPaths } from "./nav";

type Filter = "all" | SubStatus;
const FILTERS: Filter[] = ["all", "submitted", "accepted", "rejected", "withdrawn"];

type Progress = "any" | "presented" | "not_presented" | "cr_uploaded" | "cr_missing";
const PROGRESS_LABELS: Record<Progress, string> = {
  any: "Any progress",
  presented: "Presented",
  not_presented: "Accepted, not presented",
  cr_uploaded: "Camera-ready uploaded",
  cr_missing: "Presented, camera-ready missing",
};
const PROGRESS: Progress[] = ["any", "presented", "not_presented", "cr_uploaded", "cr_missing"];

function matchesProgress(s: SubSummary, p: Progress): boolean {
  switch (p) {
    case "presented":
      return s.presented === true;
    case "not_presented":
      return s.status === "accepted" && s.presented === false;
    case "cr_uploaded":
      return s.hasCameraReady === true;
    case "cr_missing":
      return s.presented === true && s.hasCameraReady === false;
    default:
      return true;
  }
}

/** /conferences/$slug/manage/submissions */
export function ChairSubmissionsPage() {
  const slug = useManagedSlug();
  const conf = useManaged();
  const q = useQuery(conferenceSubmissionsQuery(slug));
  const [filter, setFilter] = useState<Filter>("all");
  const [search, setSearch] = useState("");
  const [progress, setProgress] = useState<Progress>("any");

  const counts = useMemo(() => {
    const c: Record<Filter, number> = { all: 0, submitted: 0, accepted: 0, rejected: 0, withdrawn: 0 };
    for (const s of q.data ?? []) {
      c.all++;
      c[s.status]++;
    }
    return c;
  }, [q.data]);

  const progressCounts = useMemo(() => {
    const c = {} as Record<Progress, number>;
    for (const p of PROGRESS) c[p] = (q.data ?? []).filter((s) => matchesProgress(s, p)).length;
    return c;
  }, [q.data]);

  const rows = useMemo(() => {
    const needle = search.trim().toLowerCase();
    return (q.data ?? []).filter(
      (s) =>
        (filter === "all" || s.status === filter) &&
        matchesProgress(s, progress) &&
        (!needle || s.title.toLowerCase().includes(needle) || s.authorNames.toLowerCase().includes(needle) || String(s.number) === needle.replace(/^#/, "")),
    );
  }, [q.data, filter, search, progress]);

  if (q.isPending) return <PageSpinner />;
  if (q.isError) return <QueryError error={q.error} />;

  return (
    <div className="space-y-5">
      <SectionHeading
        title="Submissions"
        description={`${counts.all} ${counts.all === 1 ? "submission" : "submissions"} in total${counts.withdrawn ? `, ${counts.withdrawn} withdrawn` : ""}.`}
      />
      {counts.all === 0 ? (
        <EmptyState icon={<Inbox />} title="No submissions yet">
          Papers appear here as soon as authors submit them.
        </EmptyState>
      ) : (
        <>
          <div className="relative">
            <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted" aria-hidden />
            <input
              type="search"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="Search by title, author or number"
              aria-label="Search submissions"
              className="block h-10 w-full rounded-md border border-line bg-surface pl-9 pr-3 text-sm placeholder:text-muted/70 focus:border-brand focus:outline-none focus:ring-2 focus:ring-brand/20"
            />
          </div>
          <Tabs
            label="Filter by status"
            value={filter}
            onChange={setFilter}
            items={FILTERS.map((f) => ({ value: f, label: f === "all" ? "All" : SUB_STATUS_LABELS[f], count: counts[f] }))}
          />
          {(progressCounts.presented > 0 || progressCounts.not_presented > 0) && (
            <Tabs
              label="Filter by presentation and camera-ready progress"
              value={progress}
              onChange={setProgress}
              items={PROGRESS.map((v) => ({ value: v, label: PROGRESS_LABELS[v], count: v === "any" ? undefined : progressCounts[v] }))}
            />
          )}
          {rows.length === 0 ? (
            <p className="py-8 text-center text-sm text-muted">No submissions match.</p>
          ) : (
            <>
              <p className="text-sm text-muted" aria-live="polite">
                Showing {rows.length} of {counts.all}
              </p>
              <DesktopTable rows={rows} tz={conf.timezone} />
              <MobileCards rows={rows} tz={conf.timezone} />
            </>
          )}
        </>
      )}
    </div>
  );
}

function PaperFlag({ has }: { has: boolean }) {
  return has ? (
    <span className="inline-flex items-center gap-1 text-success">
      <FileCheck2 className="size-4" aria-hidden /> PDF
    </span>
  ) : (
    <span className="inline-flex items-center gap-1 text-danger">
      <FileX2 className="size-4" aria-hidden /> No paper
    </span>
  );
}

/** Presented / camera-ready state of an accepted paper (chair view); other papers show a dash. */
function ProgressCell({ s }: { s: SubSummary }) {
  if (s.presented === undefined) return <span className="text-muted">—</span>;
  return (
    <div className="space-y-0.5">
      <div>{s.presented ? <span className="inline-flex items-center gap-1 text-success"><Check className="size-4" aria-hidden /> Presented</span> : <span className="text-muted">Not presented</span>}</div>
      <div>
        {s.hasCameraReady ? (
          <span className="inline-flex items-center gap-1 text-success"><FileCheck2 className="size-4" aria-hidden /> Camera-ready</span>
        ) : s.presented ? (
          <span className="inline-flex items-center gap-1 text-danger"><TriangleAlert className="size-4" aria-hidden /> Camera-ready missing</span>
        ) : (
          <span className="text-muted">No camera-ready</span>
        )}
      </div>
    </div>
  );
}

function DesktopTable({ rows, tz }: { rows: SubSummary[]; tz: string }) {
  return (
    <Card className="hidden overflow-x-auto xl:block">
      <table className="w-full text-left text-sm">
        <thead className="border-b border-line bg-paper/60 text-xs uppercase tracking-wide text-muted">
          <tr>
            <th scope="col" className="px-4 py-2.5 font-medium">#</th>
            <th scope="col" className="px-4 py-2.5 font-medium">Title</th>
            <th scope="col" className="px-4 py-2.5 font-medium">Authors</th>
            <th scope="col" className="px-4 py-2.5 font-medium">Track</th>
            <th scope="col" className="px-4 py-2.5 font-medium">Status</th>
            <th scope="col" className="px-4 py-2.5 font-medium">Submitted</th>
            <th scope="col" className="px-4 py-2.5 font-medium">Paper</th>
            <th scope="col" className="px-4 py-2.5 font-medium">After the decision</th>
          </tr>
        </thead>
        <tbody className="divide-y divide-line">
          {rows.map((s) => (
            <tr key={s.id} className="align-top hover:bg-paper/60">
              <td className="px-4 py-3 font-medium tabular-nums text-muted">{s.number}</td>
              <td className="min-w-64 px-4 py-3">
                <Link to={subPaths.detail(s.id)} className="font-medium hover:text-brand hover:underline">
                  {s.title}
                </Link>
              </td>
              <td className="min-w-40 px-4 py-3 text-muted">{s.authorNames}</td>
              <td className="px-4 py-3">{s.trackName ?? <span className="text-muted">—</span>}</td>
              <td className="px-4 py-3">
                <SubStatusBadge status={s.status} />
              </td>
              <td className="whitespace-nowrap px-4 py-3 text-muted" title={formatInstant(s.createdAt, tz)}>{formatDay(s.createdAt.slice(0, 10), { day: "numeric", month: "short", year: "numeric" })}</td>
              <td className="whitespace-nowrap px-4 py-3">
                <PaperFlag has={s.hasPaper} />
              </td>
              <td className="whitespace-nowrap px-4 py-3">
                <ProgressCell s={s} />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </Card>
  );
}

function MobileCards({ rows, tz }: { rows: SubSummary[]; tz: string }) {
  return (
    <ul className="space-y-3 xl:hidden">
      {rows.map((s) => (
        <li key={s.id}>
          <Card className="relative p-4">
            <div className="flex flex-wrap items-center gap-2 text-sm">
              <span className="font-medium tabular-nums text-muted">#{s.number}</span>
              <SubStatusBadge status={s.status} />
              {s.trackName && <span className="text-muted">· {s.trackName}</span>}
            </div>
            <Link to={subPaths.detail(s.id)} className="mt-1 block break-words font-medium after:absolute after:inset-0 hover:text-brand">
              {s.title}
            </Link>
            <p className="mt-0.5 text-sm text-muted">{s.authorNames}</p>
            <div className="mt-2 flex flex-wrap items-center justify-between gap-2 text-xs">
              <span className="text-muted">{formatInstant(s.createdAt, tz)}</span>
              <PaperFlag has={s.hasPaper} />
            </div>
            {s.presented !== undefined && (
              <div className="mt-2 text-xs">
                <ProgressCell s={s} />
              </div>
            )}
          </Card>
        </li>
      ))}
    </ul>
  );
}

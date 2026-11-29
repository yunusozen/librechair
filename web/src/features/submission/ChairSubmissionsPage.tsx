import { useMemo, useState } from "react";
import { Link } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { FileCheck2, FileX2, Inbox, Search } from "lucide-react";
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

/** /conferences/$slug/manage/submissions */
export function ChairSubmissionsPage() {
  const slug = useManagedSlug();
  const conf = useManaged();
  const q = useQuery(conferenceSubmissionsQuery(slug));
  const [filter, setFilter] = useState<Filter>("all");
  const [search, setSearch] = useState("");

  const counts = useMemo(() => {
    const c: Record<Filter, number> = { all: 0, submitted: 0, accepted: 0, rejected: 0, withdrawn: 0 };
    for (const s of q.data ?? []) {
      c.all++;
      c[s.status]++;
    }
    return c;
  }, [q.data]);

  const rows = useMemo(() => {
    const needle = search.trim().toLowerCase();
    return (q.data ?? []).filter(
      (s) =>
        (filter === "all" || s.status === filter) &&
        (!needle || s.title.toLowerCase().includes(needle) || s.authorNames.toLowerCase().includes(needle) || String(s.number) === needle.replace(/^#/, "")),
    );
  }, [q.data, filter, search]);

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
          </Card>
        </li>
      ))}
    </ul>
  );
}

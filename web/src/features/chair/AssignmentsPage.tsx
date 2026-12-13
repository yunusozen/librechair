import { useMemo, useState } from "react";
import { Link } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { AlertTriangle, Eye, Inbox, Plus, Shuffle, Wand2 } from "lucide-react";
import { cn } from "@/lib/cn";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card, CardBody } from "@/components/ui/card";
import { ConfirmDialog } from "@/components/ui/dialog";
import { EmptyState } from "@/components/ui/empty-state";
import { Field } from "@/components/ui/field";
import { SectionHeading } from "@/components/ui/page-header";
import { PageSpinner } from "@/components/ui/spinner";
import { Tabs } from "@/components/ui/tabs";
import { QueryError } from "@/features/conference/components";
import { useManagedSlug } from "./ManageLayout";
import {
  assignmentDataQuery,
  errorText,
  isReviewSubmittedError,
  reviewPaths,
  useAssign,
  useAutoAssign,
  useUnassign,
  type AssignmentPaper,
  type RevAssignmentData,
  type RevAssignmentRef,
  type RevAutoAssignResult,
  type RevReviewerChip,
} from "./review/api";
import { AddReviewerControl, buildIndex, loadText, type AssignmentIndex } from "./review/assign";
import { RemoveChipButton, ReviewerChip, SearchBox, useToast } from "./review/components";
import { PREFERENCE_ICONS, PREFERENCE_LABELS } from "./review/labels";

type Filter = "all" | "under" | "over" | "nobids";
const FILTER_LABELS: Record<Filter, string> = { all: "All", under: "Under target", over: "Over target", nobids: "No positive bids" };

type Toast = (m: string, k?: "success" | "error") => void;

/** /conferences/$slug/manage/assignments */
export function AssignmentsPage() {
  const slug = useManagedSlug();
  const q = useQuery(assignmentDataQuery(slug));
  const idx = useMemo(() => (q.data ? buildIndex(q.data) : null), [q.data]);
  const toast = useToast();

  if (q.isPending) return <PageSpinner />;
  if (q.isError || !idx) return <QueryError error={q.error} />;
  const d = q.data;

  return (
    <div className="space-y-6">
      <SectionHeading
        title="Assignments"
        description={
          <>
            Assign PC members to papers manually or automatically. Target: {d.reviewersPerPaper} {d.reviewersPerPaper === 1 ? "reviewer" : "reviewers"} per paper.{" "}
            <Link to={reviewPaths.overview(slug)} className="font-medium text-brand hover:underline">
              Review progress
            </Link>
          </>
        }
      />
      {d.papers.length === 0 ? (
        <EmptyState icon={<Inbox />} title="No papers to assign">
          Active submissions appear here once authors submit them.
        </EmptyState>
      ) : d.reviewers.length === 0 ? (
        <EmptyState icon={<Inbox />} title="No reviewers yet">
          Invite PC members on the committee page before assigning papers.
        </EmptyState>
      ) : (
        <>
          <BiddingSummary d={d} idx={idx} />
          <AutoAssignPanel d={d} onToast={toast.show} />
          <div className="grid gap-6 2xl:grid-cols-[minmax(0,1fr)_20rem]">
            <PaperList d={d} idx={idx} onToast={toast.show} />
            <ReviewerLoad d={d} idx={idx} />
          </div>
        </>
      )}
      {toast.node}
    </div>
  );
}

function BiddingSummary({ d, idx }: { d: RevAssignmentData; idx: AssignmentIndex }) {
  const bidders = d.reviewers.filter((r) => idx.reviewerBids.has(r.userId)).length;
  const pct = d.reviewers.length ? Math.round((bidders / d.reviewers.length) * 100) : 0;
  const noPositive = d.papers.filter((p) => !idx.positiveBids.get(p.submissionId));
  const underCount = d.papers.filter((p) => activeCount(idx, p.submissionId) < d.reviewersPerPaper).length;
  return (
    <dl className="grid grid-cols-1 gap-3 sm:grid-cols-3">
      <div className="rounded-lg border border-line bg-surface px-4 py-3">
        <dt className="text-xs font-medium uppercase tracking-wide text-muted">Reviewers who bid</dt>
        <dd className="mt-1 text-2xl font-semibold tabular-nums">{pct}%</dd>
        <dd className="text-xs text-muted">
          {bidders} of {d.reviewers.length}
        </dd>
        <dd className="mt-1.5 h-1.5 overflow-hidden rounded-full bg-paper ring-1 ring-line" aria-hidden>
          <div className="h-full bg-brand" style={{ width: `${pct}%` }} />
        </dd>
      </div>
      <div className={cn("rounded-lg border px-4 py-3", noPositive.length ? "border-accent/40 bg-accent/5" : "border-line bg-surface")}>
        <dt className="text-xs font-medium uppercase tracking-wide text-muted">Papers without positive bids</dt>
        <dd className={cn("mt-1 text-2xl font-semibold tabular-nums", noPositive.length > 0 && "text-[#8a6320]")}>{noPositive.length}</dd>
        <dd className="text-xs text-muted">No eager or willing bid. Filter “No positive bids” to see them.</dd>
      </div>
      <div className="rounded-lg border border-line bg-surface px-4 py-3">
        <dt className="text-xs font-medium uppercase tracking-wide text-muted">Papers under target</dt>
        <dd className={cn("mt-1 text-2xl font-semibold tabular-nums", underCount > 0 && "text-danger")}>{underCount}</dd>
        <dd className="text-xs text-muted">of {d.papers.length} papers</dd>
      </div>
    </dl>
  );
}

function activeCount(idx: AssignmentIndex, submissionId: string) {
  return (idx.assignments.get(submissionId) ?? []).filter((a) => a.status !== "declined").length;
}

function AutoAssignPanel({ d, onToast }: { d: RevAssignmentData; onToast: Toast }) {
  const slug = useManagedSlug();
  const auto = useAutoAssign(slug);
  const [perPaper, setPerPaper] = useState(String(d.reviewersPerPaper));
  const [preview, setPreview] = useState<RevAutoAssignResult | null>(null);
  const [confirm, setConfirm] = useState(false);
  const n = Number(perPaper);
  const valid = Number.isInteger(n) && n >= 1 && n <= 10;

  const groups = useMemo(() => {
    const m = new Map<string, { number: number; title: string; items: RevAutoAssignResult["proposals"] }>();
    for (const p of preview?.proposals ?? []) {
      const g = m.get(p.submissionId);
      if (g) g.items.push(p);
      else m.set(p.submissionId, { number: p.number, title: p.title, items: [p] });
    }
    return [...m.entries()].sort((a, b) => a[1].number - b[1].number);
  }, [preview]);

  const run = (dryRun: boolean) =>
    auto.mutate(
      { dryRun, reviewersPerPaper: n },
      {
        onSuccess: (res) => {
          if (dryRun) setPreview(res);
          else {
            setConfirm(false);
            setPreview(null);
            onToast(`${res.proposals.length} ${res.proposals.length === 1 ? "assignment" : "assignments"} created. Reviewers are being emailed.`);
          }
        },
      },
    );

  const count = preview?.proposals.length ?? 0;
  return (
    <Card>
      <CardBody className="space-y-4">
        <div>
          <h3 className="flex items-center gap-2 text-xl font-semibold">
            <Wand2 className="size-5 text-muted" aria-hidden /> Automatic assignment
          </h3>
          <p className="mt-1 text-sm text-muted">
            Fills every paper up to the target using bids (eager, willing, in a pinch), topic matches and balanced load. Existing assignments are kept and conflicts respected.
          </p>
        </div>
        <form
          className="flex flex-wrap items-end gap-3"
          onSubmit={(e) => {
            e.preventDefault();
            if (valid) run(true);
          }}
        >
          <Field
            label="Reviewers per paper"
            type="number"
            min={1}
            max={10}
            value={perPaper}
            onChange={(e) => {
              setPerPaper(e.target.value);
              setPreview(null);
            }}
            error={valid ? undefined : "Enter a number from 1 to 10."}
            className="w-44"
          />
          <Button type="submit" variant="secondary" disabled={!valid} loading={auto.isPending && auto.variables?.dryRun === true}>
            <Eye className="size-4" aria-hidden /> Preview
          </Button>
          {preview && count > 0 && (
            <Button type="button" onClick={() => setConfirm(true)}>
              <Shuffle className="size-4" aria-hidden /> Apply {count} {count === 1 ? "assignment" : "assignments"}
            </Button>
          )}
        </form>
        {auto.error && <Alert kind="error">{errorText(auto.error)}</Alert>}

        {preview && (
          <div className="space-y-3 border-t border-line pt-4" aria-live="polite">
            {count === 0 ? (
              <p className="text-sm text-muted">No new assignments needed{preview.unfilled.length ? " or possible" : ""}.</p>
            ) : (
              <p className="text-sm">
                <span className="font-medium">{count}</span> proposed {count === 1 ? "assignment" : "assignments"} for {groups.length} {groups.length === 1 ? "paper" : "papers"}.
              </p>
            )}
            {preview.unfilled.length > 0 && (
              <Alert kind="error">
                <p className="font-medium">
                  {preview.unfilled.length} {preview.unfilled.length === 1 ? "paper" : "papers"} cannot reach the target (not enough eligible reviewers):
                </p>
                <p className="mt-1">{preview.unfilled.map((u) => `#${u.number} (${u.missing} missing)`).join(", ")}</p>
              </Alert>
            )}
            {groups.length > 0 && (
              <ul className="max-h-[28rem] divide-y divide-line overflow-y-auto rounded-md border border-line">
                {groups.map(([id, g]) => (
                  <li key={id} className="px-3 py-2.5">
                    <p className="break-words text-sm font-medium">
                      <span className="tabular-nums text-muted">#{g.number}</span> {g.title}
                    </p>
                    <ul className="mt-1 space-y-0.5 text-sm">
                      {g.items.map((p) => (
                        <li key={p.reviewerId} className="flex flex-wrap gap-x-2">
                          <span>{p.reviewerName}</span>
                          <span className="text-muted">· {p.reason}</span>
                        </li>
                      ))}
                    </ul>
                  </li>
                ))}
              </ul>
            )}
          </div>
        )}
      </CardBody>
      <ConfirmDialog
        open={confirm}
        onClose={() => setConfirm(false)}
        onConfirm={() => run(false)}
        title={`Apply ${count} ${count === 1 ? "assignment" : "assignments"}?`}
        confirmLabel="Apply and email reviewers"
        loading={auto.isPending && auto.variables?.dryRun === false}
      >
        <p>
          The assignments are created and <strong>each reviewer is emailed</strong> about their new papers. The result is recalculated when you apply, so it can differ slightly from the
          preview if assignments changed in the meantime.
        </p>
        {auto.error && <Alert kind="error">{errorText(auto.error)}</Alert>}
      </ConfirmDialog>
    </Card>
  );
}

function PaperList({ d, idx, onToast }: { d: RevAssignmentData; idx: AssignmentIndex; onToast: Toast }) {
  const slug = useManagedSlug();
  const assign = useAssign(slug);
  const unassign = useUnassign(slug);
  const [filter, setFilter] = useState<Filter>("all");
  const [search, setSearch] = useState("");
  const [openPaper, setOpenPaper] = useState<string | null>(null);
  const [removing, setRemoving] = useState<{ a: RevAssignmentRef; name: string; force: boolean } | null>(null);
  const [removeError, setRemoveError] = useState<string | null>(null);
  const [rowError, setRowError] = useState<{ paper: string; msg: string } | null>(null);
  const target = d.reviewersPerPaper;

  const test: Record<Filter, (p: AssignmentPaper) => boolean> = {
    all: () => true,
    under: (p) => activeCount(idx, p.submissionId) < target,
    over: (p) => activeCount(idx, p.submissionId) > target,
    nobids: (p) => !idx.positiveBids.get(p.submissionId),
  };
  const counts = (Object.keys(FILTER_LABELS) as Filter[]).reduce(
    (acc, f) => ({ ...acc, [f]: d.papers.filter(test[f]).length }),
    {} as Record<Filter, number>,
  );
  const needle = search.trim().toLowerCase();
  const num = needle.replace(/^#/, "");
  const rows = d.papers
    .filter(
      (p) =>
        test[filter](p) &&
        (!needle ||
          p.title.toLowerCase().includes(needle) ||
          p.authorNames.toLowerCase().includes(needle) ||
          String(p.number) === num ||
          (idx.assignments.get(p.submissionId) ?? []).some((a) => idx.reviewers.get(a.reviewerId)?.name.toLowerCase().includes(needle))),
    )
    .sort((a, b) => a.number - b.number);

  const doRemove = () => {
    if (!removing) return;
    setRemoveError(null);
    unassign.mutate(
      { assignmentId: removing.a.id, force: removing.force },
      {
        onSuccess: () => {
          onToast(`${removing.name} removed${removing.force ? " and the review deleted" : ""}.`);
          setRemoving(null);
        },
        onError: (e) => {
          if (!removing.force && isReviewSubmittedError(e)) setRemoving({ ...removing, force: true });
          else setRemoveError(errorText(e));
        },
      },
    );
  };

  return (
    <section aria-labelledby="papers-h" className="min-w-0 space-y-4">
      <h3 id="papers-h" className="text-xl font-semibold">
        Papers
      </h3>
      <SearchBox value={search} onChange={setSearch} placeholder="Search by title, author, number or reviewer" label="Search papers" />
      <Tabs label="Filter papers" className="flex-wrap overflow-visible" value={filter} onChange={setFilter} items={(Object.keys(FILTER_LABELS) as Filter[]).map((f) => ({ value: f, label: FILTER_LABELS[f], count: counts[f] }))} />
      {rows.length === 0 ? (
        <p className="py-8 text-center text-sm text-muted">No papers match.</p>
      ) : (
        <Card>
          <ul className="divide-y divide-line">
            {rows.map((p) => {
              const list = idx.assignments.get(p.submissionId) ?? [];
              const active = activeCount(idx, p.submissionId);
              const bids = idx.bids.get(p.submissionId);
              const open = openPaper === p.submissionId;
              return (
                <li key={p.submissionId} className="px-4 py-3.5">
                  <div className="flex flex-wrap items-start justify-between gap-x-4 gap-y-1">
                    <div className="min-w-0 flex-1">
                      <Link to={reviewPaths.paper(slug, p.submissionId)} className="break-words font-medium hover:text-brand hover:underline">
                        <span className="tabular-nums text-muted">#{p.number}</span> {p.title}
                      </Link>
                      <p className="truncate text-sm text-muted">{p.authorNames}</p>
                      {p.trackName && (
                        <span className="mt-1 inline-block rounded-full border border-line px-2 py-0.5 text-xs font-medium text-muted" title="Track">
                          {p.trackName}
                        </span>
                      )}
                    </div>
                    <TargetBadge active={active} target={target} pending={list.filter((a) => a.status === "pending").length} />
                  </div>
                  <div className="mt-2 flex flex-wrap items-center gap-1.5">
                    {list.map((a) => {
                      const r = idx.reviewers.get(a.reviewerId);
                      const name = r?.name ?? "Former PC member";
                      const pref = bids?.get(a.reviewerId);
                      const chip: RevReviewerChip = { assignmentId: a.id, reviewerId: a.reviewerId, name: pref ? `${PREFERENCE_ICONS[pref]} ${name}` : name, status: a.status, reviewStatus: a.reviewStatus };
                      return (
                        <ReviewerChip
                          key={a.id}
                          chip={chip}
                          tz="UTC"
                          actions={<RemoveChipButton name={name} onRemove={() => setRemoving({ a, name, force: false })} busy={unassign.isPending && unassign.variables?.assignmentId === a.id} />}
                        />
                      );
                    })}
                    {!open && (
                      <button
                        type="button"
                        onClick={() => {
                          setOpenPaper(p.submissionId);
                          setRowError(null);
                        }}
                        className="inline-flex items-center gap-1 rounded-full border border-dashed border-line px-2 py-0.5 text-xs font-medium text-brand hover:border-brand hover:bg-brand-soft"
                        aria-label={`Add reviewer to paper ${p.number}`}
                      >
                        <Plus className="size-3" aria-hidden /> Add
                      </button>
                    )}
                    {!idx.positiveBids.get(p.submissionId) && (
                      <span className="inline-flex items-center gap-1 text-xs text-[#8a6320]">
                        <AlertTriangle className="size-3" aria-hidden /> no positive bids
                      </span>
                    )}
                  </div>
                  {open && (
                    <div className="mt-3">
                      <AddReviewerControl
                        idx={idx}
                        paper={p}
                        autoFocus
                        busy={assign.isPending && assign.variables?.submissionId === p.submissionId}
                        onCancel={() => setOpenPaper(null)}
                        onAdd={(reviewerId) =>
                          assign.mutate(
                            { submissionId: p.submissionId, reviewerId },
                            {
                              onSuccess: () => {
                                setOpenPaper(null);
                                onToast(`${idx.reviewers.get(reviewerId)?.name ?? "Reviewer"} assigned to #${p.number} and notified by email.`);
                              },
                              onError: (e) => setRowError({ paper: p.submissionId, msg: errorText(e) }),
                            },
                          )
                        }
                      />
                    </div>
                  )}
                  {rowError?.paper === p.submissionId && (
                    <Alert kind="error" className="mt-2">
                      {rowError.msg}
                    </Alert>
                  )}
                </li>
              );
            })}
          </ul>
        </Card>
      )}
      <p className="text-xs text-muted">
        Chip prefixes show the reviewer's bid: {(["eager", "willing", "pinch", "no"] as const).map((k) => `${PREFERENCE_ICONS[k]} ${PREFERENCE_LABELS[k]}`).join(", ")}.
      </p>

      <ConfirmDialog
        open={removing !== null}
        onClose={() => {
          setRemoving(null);
          setRemoveError(null);
        }}
        onConfirm={doRemove}
        danger
        loading={unassign.isPending}
        title={removing?.force ? "Remove reviewer and delete the review?" : `Remove ${removing?.name ?? "reviewer"}?`}
        confirmLabel={removing?.force ? "Remove anyway (deletes the review)" : "Remove reviewer"}
      >
        {removing?.force ? (
          <p>{removing.name} has already submitted a review for this paper. Removing the assignment permanently deletes the review. This cannot be undone.</p>
        ) : (
          <p>The assignment of {removing?.name} is removed.</p>
        )}
        {removeError && <Alert kind="error">{removeError}</Alert>}
      </ConfirmDialog>
    </section>
  );
}

function TargetBadge({ active, target, pending }: { active: number; target: number; pending: number }) {
  const tone = active < target ? "text-danger bg-danger-soft border-danger/20" : active > target ? "text-[#8a6320] bg-accent/10 border-accent/25" : "text-success bg-success-soft border-success/20";
  const note = active < target ? `${target - active} under target` : active > target ? `${active - target} over target` : "on target";
  return (
    <span className={cn("whitespace-nowrap rounded-full border px-2 py-0.5 text-xs font-medium tabular-nums", tone)} title={note}>
      {active} / {target}
      {pending > 0 && <span className="font-normal opacity-80"> · {pending} pending</span>}
      <span className="sr-only"> reviewers, {note}</span>
    </span>
  );
}

function ReviewerLoad({ d, idx }: { d: RevAssignmentData; idx: AssignmentIndex }) {
  const [sort, setSort] = useState<"load" | "name">("load");
  const rows = [...d.reviewers].sort((a, b) => (sort === "name" ? a.name.localeCompare(b.name) : b.load - a.load || a.name.localeCompare(b.name)));
  return (
    <section aria-labelledby="load-h" className="min-w-0">
      <Card className="2xl:sticky 2xl:top-4">
        <div className="flex items-center justify-between gap-2 border-b border-line px-4 py-3">
          <h3 id="load-h" className="font-semibold">
            Reviewer load
          </h3>
          <button type="button" onClick={() => setSort(sort === "load" ? "name" : "load")} className="text-xs font-medium text-brand hover:underline">
            Sort by {sort === "load" ? "name" : "load"}
          </button>
        </div>
        <div className="max-h-[36rem] overflow-y-auto">
          <table className="w-full text-left text-sm">
            <thead className="sticky top-0 bg-surface text-xs uppercase tracking-wide text-muted">
              <tr>
                <th scope="col" className="px-4 py-2 font-medium">Reviewer</th>
                <th scope="col" className="px-2 py-2 text-right font-medium">Load</th>
                <th scope="col" className="px-4 py-2 text-right font-medium">
                  <span title="Eager / willing bids">Bids</span>
                </th>
              </tr>
            </thead>
            <tbody className="divide-y divide-line">
              {rows.map((r) => {
                const b = idx.reviewerBids.get(r.userId);
                const max = r.maxReviews ?? null;
                const over = max !== null && r.load > max;
                const full = max !== null && r.load >= max;
                return (
                  <tr key={r.userId}>
                    <td className="max-w-0 px-4 py-2">
                      <span className="block truncate font-medium" title={r.affiliation ? `${r.name}, ${r.affiliation}` : r.name}>
                        {r.name}
                        {r.isChair && <span className="ml-1 text-xs font-normal text-muted">(chair)</span>}
                      </span>
                    </td>
                    <td className={cn("whitespace-nowrap px-2 py-2 text-right tabular-nums", over ? "font-medium text-danger" : full ? "text-[#8a6320]" : "")}>{loadText(r)}</td>
                    <td className="whitespace-nowrap px-4 py-2 text-right tabular-nums text-muted">
                      {b ? (
                        <span title={`${b.eager} eager, ${b.willing} willing`}>
                          {b.eager} / {b.willing}
                        </span>
                      ) : (
                        <span className="text-xs">no bids</span>
                      )}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
        <p className="border-t border-line px-4 py-2 text-xs text-muted">Load counts non-declined assignments; bids show eager / willing.</p>
      </Card>
    </section>
  );
}

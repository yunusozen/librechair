import { useMemo, useState } from "react";
import { Link } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { AlertTriangle, ExternalLink, Gavel, Mail, StickyNote } from "lucide-react";
import { cn } from "@/lib/cn";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { ConfirmDialog, Dialog } from "@/components/ui/dialog";
import { EmptyState } from "@/components/ui/empty-state";
import { SectionHeading } from "@/components/ui/page-header";
import { PageSpinner } from "@/components/ui/spinner";
import { Tabs } from "@/components/ui/tabs";
import { TextareaField } from "@/components/ui/textarea";
import { QueryError } from "@/features/conference/components";
import { settingsQuery } from "@/features/conference/queries";
import { useManagedSlug } from "../ManageLayout";
import { errorText, overviewQuery, reviewPaths, type RevOverviewRow } from "../review/api";
import { Progress, SearchBox, SortSelect, StatTile, useToast } from "../review/components";
import { CONTROVERSIAL_SPREAD, formatScore } from "../review/labels";
import {
  type DecisionItem,
  type DecisionValue,
  type SubDecisionRow,
  decisionOf,
  decisionsQuery,
  isDecided,
  plural,
  useNotifyDecisions,
  useSetDecisions,
} from "./api";
import { DecisionBadge, DecisionControl, NoteIndicator, NotifiedBadge, RowCheck, SelectionBar, toggleIn } from "./components";

type Filter = "all" | "undecided" | "accepted" | "rejected" | "notNotified" | "changed";
type Sort = "weighted" | "average" | "spread" | "number";

const FILTER_LABELS: Record<Filter, string> = {
  all: "All",
  undecided: "Undecided",
  accepted: "Accepted",
  rejected: "Rejected",
  notNotified: "Not notified",
  changed: "Changed",
};

const SORTS: { value: Sort; label: string }[] = [
  { value: "weighted", label: "Weighted score" },
  { value: "average", label: "Average score" },
  { value: "spread", label: "Spread" },
  { value: "number", label: "Number" },
];

interface Row {
  d: SubDecisionRow;
  o?: RevOverviewRow;
}

/** Decided and either never notified or changed since. */
const needsNotify = (r: SubDecisionRow) => isDecided(r) && (!r.notifiedAt || r.changedSinceNotified);

const matches: Record<Filter, (r: Row) => boolean> = {
  all: () => true,
  undecided: (r) => decisionOf(r.d) === "submitted",
  accepted: (r) => r.d.status === "accepted",
  rejected: (r) => r.d.status === "rejected",
  notNotified: (r) => isDecided(r.d) && !r.d.notifiedAt,
  changed: (r) => !!r.d.notifiedAt && r.d.changedSinceNotified,
};

const isControversial = (o?: RevOverviewRow) => (o?.scoreSpread ?? 0) >= CONTROVERSIAL_SPREAD;

/** /conferences/$slug/manage/decisions */
export function DecisionsPage() {
  const slug = useManagedSlug();
  const dq = useQuery(decisionsQuery(slug));
  const oq = useQuery(overviewQuery(slug));
  const sq = useQuery(settingsQuery(slug));
  const setDecisions = useSetDecisions(slug);
  const toast = useToast();

  const [filter, setFilter] = useState<Filter>("all");
  const [sort, setSort] = useState<Sort>("weighted");
  const [search, setSearch] = useState("");
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [noteRow, setNoteRow] = useState<SubDecisionRow | null>(null);
  const [notifyOpen, setNotifyOpen] = useState(false);

  const all: Row[] = useMemo(() => {
    const byId = new Map((oq.data?.rows ?? []).map((r) => [r.submissionId, r]));
    return (dq.data ?? []).filter((d) => d.status !== "withdrawn").map((d) => ({ d, o: byId.get(d.submissionId) }));
  }, [dq.data, oq.data]);

  const counts = useMemo(() => {
    const c: Record<Filter, number> = { all: 0, undecided: 0, accepted: 0, rejected: 0, notNotified: 0, changed: 0 };
    for (const r of all) for (const f of Object.keys(c) as Filter[]) if (matches[f](r)) c[f]++;
    return c;
  }, [all]);

  const rows = useMemo(() => {
    const needle = search.trim().toLowerCase();
    const num = needle.replace(/^#/, "");
    const list = all.filter(
      (r) =>
        matches[filter](r) &&
        (!needle || r.d.title.toLowerCase().includes(needle) || String(r.d.number) === num || r.d.authorNames.toLowerCase().includes(needle)),
    );
    const v = (n: number | null | undefined) => (n === null || n === undefined ? Number.NEGATIVE_INFINITY : n);
    const cmp: Record<Sort, (a: Row, b: Row) => number> = {
      weighted: (a, b) => v(b.o?.weightedScore) - v(a.o?.weightedScore) || v(b.o?.averageScore) - v(a.o?.averageScore) || a.d.number - b.d.number,
      average: (a, b) => v(b.o?.averageScore) - v(a.o?.averageScore) || a.d.number - b.d.number,
      spread: (a, b) => v(b.o?.scoreSpread) - v(a.o?.scoreSpread) || a.d.number - b.d.number,
      number: (a, b) => a.d.number - b.d.number,
    };
    return [...list].sort(cmp[sort]);
  }, [all, filter, sort, search]);

  if (dq.isPending) return <PageSpinner />;
  if (dq.isError) return <QueryError error={dq.error} />;

  const tz = sq.data?.timezone ?? oq.data?.timezone ?? "UTC";
  const busyIds = new Set(setDecisions.isPending ? (setDecisions.variables ?? []).map((i) => i.submissionId) : []);

  const apply = (items: DecisionItem[], success: string, after?: () => void) => {
    if (items.length === 0) return;
    setDecisions.mutate(items, {
      onSuccess: () => {
        toast.show(success);
        after?.();
      },
      onError: (e) => toast.show(`Could not save: ${errorText(e)}`, "error"),
    });
  };

  const decide = (d: SubDecisionRow, decision: DecisionValue) =>
    apply([{ submissionId: d.submissionId, decision, note: d.decisionNote }], `#${d.number}: ${decision === "submitted" ? "decision cleared" : decision === "accepted" ? "accepted" : "rejected"}.`);

  const bulk = (decision: DecisionValue) => {
    const items = all
      .filter((r) => selected.has(r.d.submissionId) && decisionOf(r.d) !== decision)
      .map((r) => ({ submissionId: r.d.submissionId, decision, note: r.d.decisionNote }));
    if (items.length === 0) {
      toast.show("Nothing to change for the selected papers.");
      return;
    }
    const verb = decision === "accepted" ? "accepted" : decision === "rejected" ? "rejected" : "set to undecided";
    apply(items, `${plural(items.length, "paper")} ${verb}.`, () => setSelected(new Set()));
  };

  const toggleRow = (id: string, on: boolean) => setSelected((s) => toggleIn(s, id, on));
  const visibleIds = rows.map((r) => r.d.submissionId);
  const allVisibleSelected = visibleIds.length > 0 && visibleIds.every((id) => selected.has(id));
  const someVisibleSelected = visibleIds.some((id) => selected.has(id));
  const toggleAllVisible = (on: boolean) =>
    setSelected((s) => {
      const next = new Set(s);
      for (const id of visibleIds) {
        if (on) next.add(id);
        else next.delete(id);
      }
      return next;
    });

  const accepted = counts.accepted;
  const rejected = counts.rejected;
  const decided = accepted + rejected;
  const total = all.length;
  const pendingNotify = all.filter((r) => needsNotify(r.d)).length;

  const listProps: ListProps = {
    rows,
    slug,
    tz,
    selected,
    busyIds,
    onToggle: toggleRow,
    onDecide: decide,
    onNote: setNoteRow,
    allVisibleSelected,
    someVisibleSelected,
    onToggleAll: toggleAllVisible,
  };

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <SectionHeading
          title="Decisions"
          description="Record accept / reject decisions using the review scores. Authors see nothing until you notify them."
        />
        <Button onClick={() => setNotifyOpen(true)} disabled={decided === 0}>
          <Mail className="size-4" aria-hidden /> Notify authors
          {pendingNotify > 0 && <span className="rounded-full bg-white/20 px-1.5 text-xs tabular-nums">{pendingNotify}</span>}
        </Button>
      </div>

      <dl className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <StatTile label="Accepted" value={accepted} tone={accepted > 0 ? "success" : undefined} />
        <StatTile label="Rejected" value={rejected} />
        <StatTile label="Undecided" value={counts.undecided} hint={total ? `of ${plural(total, "paper")}` : undefined} />
        <StatTile
          label="Acceptance rate"
          value={total ? `${Math.round((accepted / total) * 100)}%` : "—"}
          hint={decided ? `${Math.round((accepted / decided) * 100)}% of decided papers` : "No decisions yet"}
        />
      </dl>

      {oq.isError && <Alert kind="error">Review scores could not be loaded: {errorText(oq.error)}</Alert>}

      {total === 0 ? (
        <EmptyState icon={<Gavel />} title="No papers to decide">
          Submitted papers appear here. Withdrawn papers are not listed.
        </EmptyState>
      ) : (
        <>
          <ThresholdHelper rows={all} busy={setDecisions.isPending} onApply={(items, n) => apply(items, `${plural(n, "paper")} accepted.`)} />

          <SearchBox value={search} onChange={setSearch} placeholder="Search by title, number or author" label="Search papers" />
          <Tabs
            label="Filter papers"
            value={filter}
            onChange={setFilter}
            items={(Object.keys(FILTER_LABELS) as Filter[]).map((f) => ({ value: f, label: FILTER_LABELS[f], count: counts[f] }))}
          />
          <div className="flex flex-wrap items-center justify-between gap-3">
            <p className="text-sm text-muted" aria-live="polite">
              Showing {rows.length} of {total}
            </p>
            <SortSelect id="decisions-sort" value={sort} onChange={setSort} options={SORTS} />
          </div>

          <SelectionBar count={selected.size} onClear={() => setSelected(new Set())}>
            <Button variant="secondary" className="h-8 px-3" disabled={setDecisions.isPending} onClick={() => bulk("accepted")}>
              Accept selected
            </Button>
            <Button variant="secondary" className="h-8 px-3" disabled={setDecisions.isPending} onClick={() => bulk("rejected")}>
              Reject selected
            </Button>
            <Button variant="secondary" className="h-8 px-3" disabled={setDecisions.isPending} onClick={() => bulk("submitted")}>
              Clear decision
            </Button>
          </SelectionBar>

          {rows.length === 0 ? (
            <p className="py-8 text-center text-sm text-muted">No papers match.</p>
          ) : (
            <>
              <DesktopTable {...listProps} />
              <MobileCards {...listProps} />
            </>
          )}
        </>
      )}

      <NoteDialog
        row={noteRow}
        onClose={() => setNoteRow(null)}
        saving={setDecisions.isPending}
        onSave={(row, note) =>
          apply([{ submissionId: row.submissionId, decision: decisionOf(row), note }], `Note saved for #${row.number}.`, () => setNoteRow(null))
        }
      />
      <NotifyDialog
        open={notifyOpen}
        onClose={() => setNotifyOpen(false)}
        rows={all.map((r) => r.d)}
        selected={selected}
        authorsSeeReviews={sq.data?.authorsSeeReviews}
        onDone={(n, skipped) => {
          setNotifyOpen(false);
          toast.show(`${plural(n, "paper")} notified${skipped ? ` (${skipped} skipped)` : ""}.`);
        }}
        onError={(e) => toast.show(`Could not notify: ${errorText(e)}`, "error")}
      />
      {toast.node}
    </div>
  );
}

interface ListProps {
  rows: Row[];
  slug: string;
  tz: string;
  selected: Set<string>;
  busyIds: Set<string>;
  onToggle: (id: string, on: boolean) => void;
  onDecide: (d: SubDecisionRow, v: DecisionValue) => void;
  onNote: (d: SubDecisionRow) => void;
  allVisibleSelected: boolean;
  someVisibleSelected: boolean;
  onToggleAll: (on: boolean) => void;
}

function Spread({ o }: { o?: RevOverviewRow }) {
  if (o?.scoreSpread === null || o?.scoreSpread === undefined) return <span className="text-muted">—</span>;
  const hot = isControversial(o);
  return (
    <span className={cn("inline-flex items-center gap-1 tabular-nums", hot && "font-medium text-danger")} title={hot ? "Controversial: reviewers disagree strongly" : undefined}>
      {o.scoreSpread}
      {hot && (
        <span className="inline-flex items-center gap-0.5 rounded-full bg-danger-soft px-1.5 text-xs">
          <AlertTriangle className="size-3" aria-hidden /> controversial
        </span>
      )}
    </span>
  );
}

function Reviews({ o }: { o?: RevOverviewRow }) {
  if (!o) return <span className="text-sm text-muted">—</span>;
  return <Progress done={o.submittedCount} target={o.targetCount} />;
}

function NoteButton({ row, onNote }: { row: SubDecisionRow; onNote: (d: SubDecisionRow) => void }) {
  return (
    <button
      type="button"
      onClick={() => onNote(row)}
      className="inline-flex items-center gap-1 rounded-md px-1.5 py-1 text-xs font-medium text-muted hover:bg-paper hover:text-ink"
      aria-label={`${row.decisionNote.trim() ? "Edit" : "Add"} note to authors of paper ${row.number}`}
    >
      <StickyNote className="size-3.5" aria-hidden /> {row.decisionNote.trim() ? "Edit note" : "Note to authors"}
    </button>
  );
}

function ReviewsLink({ slug, row }: { slug: string; row: SubDecisionRow }) {
  return (
    <Link
      to={reviewPaths.paper(slug, row.submissionId)}
      className="inline-flex items-center gap-1 rounded-md px-1.5 py-1 text-xs font-medium text-brand hover:bg-brand-soft"
      aria-label={`Open reviews of paper ${row.number}`}
    >
      <ExternalLink className="size-3.5" aria-hidden /> Reviews
    </Link>
  );
}

function DesktopTable({ rows, slug, tz, selected, busyIds, onToggle, onDecide, onNote, allVisibleSelected, someVisibleSelected, onToggleAll }: ListProps) {
  return (
    <Card className="hidden overflow-x-auto xl:block">
      <table className="w-full text-left text-sm">
        <thead className="border-b border-line bg-paper/60 text-xs uppercase tracking-wide text-muted">
          <tr>
            <th scope="col" className="w-10 px-3 py-2.5">
              <RowCheck checked={allVisibleSelected} indeterminate={someVisibleSelected} onChange={onToggleAll} label="Select all shown papers" />
            </th>
            <th scope="col" className="px-3 py-2.5 font-medium">#</th>
            <th scope="col" className="px-3 py-2.5 font-medium">Paper</th>
            <th scope="col" className="px-3 py-2.5 font-medium">Reviews</th>
            <th scope="col" className="px-3 py-2.5 font-medium">Avg</th>
            <th scope="col" className="px-3 py-2.5 font-medium">Weighted</th>
            <th scope="col" className="px-3 py-2.5 font-medium">Spread</th>
            <th scope="col" className="px-3 py-2.5 font-medium">Decision</th>
          </tr>
        </thead>
        <tbody className="divide-y divide-line">
          {rows.map(({ d, o }) => {
            const sel = selected.has(d.submissionId);
            return (
              <tr key={d.submissionId} className={cn("align-top", sel ? "bg-brand-soft/50" : "hover:bg-paper/60", isControversial(o) && "border-l-2 border-l-danger/60")}>
                <td className="px-3 py-3">
                  <RowCheck checked={sel} onChange={(on) => onToggle(d.submissionId, on)} label={`Select paper ${d.number}`} />
                </td>
                <td className="px-3 py-3 font-medium tabular-nums text-muted">{d.number}</td>
                <td className="min-w-64 max-w-md px-3 py-3">
                  <Link to={reviewPaths.paper(slug, d.submissionId)} className="font-medium hover:text-brand hover:underline">
                    {d.title}
                  </Link>
                  <p className="mt-0.5 text-xs text-muted">{d.authorNames || "—"}</p>
                  {d.trackName && <p className="mt-0.5 text-xs text-muted">Track: {d.trackName}</p>}
                </td>
                <td className="px-3 py-3">
                  <Reviews o={o} />
                </td>
                <td className="whitespace-nowrap px-3 py-3 tabular-nums">{formatScore(o?.averageScore)}</td>
                <td className="whitespace-nowrap px-3 py-3 font-medium tabular-nums">{formatScore(o?.weightedScore)}</td>
                <td className="whitespace-nowrap px-3 py-3">
                  <Spread o={o} />
                </td>
                <td className="min-w-72 px-3 py-3">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <DecisionBadge row={d} />
                    <NotifiedBadge row={d} tz={tz} />
                    <NoteIndicator note={d.decisionNote} />
                  </div>
                  <div className="mt-2 flex flex-wrap items-center gap-1">
                    <DecisionControl value={decisionOf(d)} onChange={(v) => onDecide(d, v)} disabled={busyIds.has(d.submissionId)} paperLabel={`paper ${d.number}`} />
                    <NoteButton row={d} onNote={onNote} />
                    <ReviewsLink slug={slug} row={d} />
                  </div>
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </Card>
  );
}

function MobileCards({ rows, slug, tz, selected, busyIds, onToggle, onDecide, onNote, allVisibleSelected, onToggleAll }: ListProps) {
  return (
    <div className="space-y-3 xl:hidden">
      <Checkbox label="Select all shown papers" checked={allVisibleSelected} onChange={(e) => onToggleAll(e.target.checked)} />
      <ul className="space-y-3">
        {rows.map(({ d, o }) => {
          const sel = selected.has(d.submissionId);
          return (
            <li key={d.submissionId}>
              <Card className={cn("p-4", sel && "ring-2 ring-brand/30", isControversial(o) && "border-l-4 border-l-danger/60")}>
                <div className="flex items-start gap-3">
                  <div className="pt-0.5">
                    <RowCheck checked={sel} onChange={(on) => onToggle(d.submissionId, on)} label={`Select paper ${d.number}`} />
                  </div>
                  <div className="min-w-0 flex-1">
                    <span className="text-sm font-medium tabular-nums text-muted">#{d.number}</span>
                    {d.trackName && <span className="ml-2 text-xs text-muted">{d.trackName}</span>}
                    <Link to={reviewPaths.paper(slug, d.submissionId)} className="mt-0.5 block break-words font-medium hover:text-brand">
                      {d.title}
                    </Link>
                    <p className="mt-0.5 break-words text-xs text-muted">{d.authorNames || "—"}</p>
                  </div>
                </div>
                <div className="mt-3 grid grid-cols-2 gap-x-4 gap-y-2 text-sm sm:grid-cols-4">
                  <div className="col-span-2 sm:col-span-1">
                    <Reviews o={o} />
                  </div>
                  <div>
                    <span className="block text-xs text-muted">Avg / weighted</span>
                    <span className="tabular-nums">
                      {formatScore(o?.averageScore)} / <span className="font-medium">{formatScore(o?.weightedScore)}</span>
                    </span>
                  </div>
                  <div>
                    <span className="block text-xs text-muted">Spread</span>
                    <Spread o={o} />
                  </div>
                </div>
                <div className="mt-3 flex flex-wrap items-center gap-1.5">
                  <DecisionBadge row={d} />
                  <NotifiedBadge row={d} tz={tz} />
                  <NoteIndicator note={d.decisionNote} />
                </div>
                <div className="mt-2 flex flex-wrap items-center gap-1">
                  <DecisionControl value={decisionOf(d)} onChange={(v) => onDecide(d, v)} disabled={busyIds.has(d.submissionId)} paperLabel={`paper ${d.number}`} />
                  <NoteButton row={d} onNote={onNote} />
                  <ReviewsLink slug={slug} row={d} />
                </div>
              </Card>
            </li>
          );
        })}
      </ul>
    </div>
  );
}

function NoteDialog({ row, onClose, onSave, saving }: { row: SubDecisionRow | null; onClose: () => void; onSave: (row: SubDecisionRow, note: string) => void; saving: boolean }) {
  // Keyed on the row so the draft resets whenever a different paper is opened.
  return <NoteDialogInner key={row?.submissionId ?? "none"} row={row} onClose={onClose} onSave={onSave} saving={saving} />;
}

function NoteDialogInner({ row, onClose, onSave, saving }: { row: SubDecisionRow | null; onClose: () => void; onSave: (row: SubDecisionRow, note: string) => void; saving: boolean }) {
  const [note, setNote] = useState(row?.decisionNote ?? "");
  return (
    <Dialog
      open={!!row}
      onClose={onClose}
      title="Note to authors"
      description={row ? `#${row.number} ${row.title}` : undefined}
      footer={
        <>
          <Button variant="secondary" onClick={onClose} disabled={saving}>
            Cancel
          </Button>
          <Button onClick={() => row && onSave(row, note.trim())} loading={saving}>
            Save note
          </Button>
        </>
      }
    >
      <TextareaField
        label="Personal note"
        rows={6}
        value={note}
        onChange={(e) => setNote(e.target.value)}
        hint="Included in the decision email and shown to the authors with the decision. Saving does not notify anyone."
      />
      {row && row.notifiedAt && <p className="mt-3 text-sm text-[#8a6320]">Authors were already notified. Changing the note marks the paper as changed since notified.</p>}
    </Dialog>
  );
}

function ThresholdHelper({ rows, busy, onApply }: { rows: Row[]; busy: boolean; onApply: (items: DecisionItem[], n: number) => void }) {
  const [raw, setRaw] = useState("1");
  const [confirm, setConfirm] = useState(false);
  const x = Number.parseFloat(raw);
  const valid = raw.trim() !== "" && Number.isFinite(x);
  const hits = valid ? rows.filter((r) => r.o?.weightedScore !== null && r.o?.weightedScore !== undefined && r.o.weightedScore >= x) : [];
  const toChange = hits.filter((r) => r.d.status !== "accepted");
  const fromRejected = toChange.filter((r) => r.d.status === "rejected").length;
  const alreadyNotified = toChange.filter((r) => r.d.notifiedAt).length;

  return (
    <Card className="flex flex-wrap items-end gap-3 px-4 py-3">
      <div>
        <label htmlFor="threshold" className="block text-sm font-medium">
          Accept all with weighted score ≥
        </label>
        <input
          id="threshold"
          type="number"
          step="0.1"
          min={-3}
          max={3}
          value={raw}
          onChange={(e) => setRaw(e.target.value)}
          className="mt-1 block h-9 w-24 rounded-md border border-line bg-surface px-3 text-sm tabular-nums focus:border-brand focus:outline-none focus:ring-2 focus:ring-brand/20"
        />
      </div>
      <p className="min-w-48 flex-1 text-sm text-muted" aria-live="polite">
        {valid ? (
          <>
            {plural(hits.length, "paper")} at or above {formatScore(x)}; <span className="font-medium text-ink">{toChange.length}</span> would change to Accept.
          </>
        ) : (
          "Enter a score between −3 and +3."
        )}
      </p>
      <Button variant="secondary" disabled={!valid || toChange.length === 0 || busy} onClick={() => setConfirm(true)}>
        Preview &amp; apply
      </Button>
      <ConfirmDialog
        open={confirm}
        onClose={() => setConfirm(false)}
        title={`Accept ${plural(toChange.length, "paper")}?`}
        confirmLabel={`Accept ${toChange.length}`}
        loading={busy}
        onConfirm={() => {
          onApply(
            toChange.map((r) => ({ submissionId: r.d.submissionId, decision: "accepted" as const, note: r.d.decisionNote })),
            toChange.length,
          );
          setConfirm(false);
        }}
      >
        <p>
          Every paper with a weighted score of {formatScore(x)} or higher that is not yet accepted will be marked <strong>Accept</strong>. Papers without submitted reviews are not
          affected. No email is sent until you notify authors.
        </p>
        {fromRejected > 0 && <p className="text-danger">{plural(fromRejected, "paper is", "papers are")} currently rejected and will be changed.</p>}
        {alreadyNotified > 0 && <p className="text-[#8a6320]">{plural(alreadyNotified, "paper was", "papers were")} already notified; they will show as changed since notified.</p>}
        <ul className="max-h-48 overflow-y-auto rounded-md border border-line text-xs">
          {toChange.map((r) => (
            <li key={r.d.submissionId} className="flex gap-2 border-b border-line px-2 py-1 last:border-0">
              <span className="tabular-nums text-muted">#{r.d.number}</span>
              <span className="min-w-0 flex-1 truncate">{r.d.title}</span>
              <span className="tabular-nums">{formatScore(r.o?.weightedScore)}</span>
            </li>
          ))}
        </ul>
      </ConfirmDialog>
    </Card>
  );
}

function NotifyDialog({
  open,
  onClose,
  rows,
  selected,
  authorsSeeReviews,
  onDone,
  onError,
}: {
  open: boolean;
  onClose: () => void;
  rows: SubDecisionRow[];
  selected: Set<string>;
  authorsSeeReviews?: boolean;
  onDone: (notified: number, skipped: number) => void;
  onError: (e: unknown) => void;
}) {
  const slug = useManagedSlug();
  const notify = useNotifyDecisions(slug);
  const [renotify, setRenotify] = useState(false);
  const [onlySelected, setOnlySelected] = useState(false);

  const selectedDecided = rows.filter((r) => selected.has(r.submissionId) && isDecided(r));
  const scope = onlySelected && selectedDecided.length > 0 ? selectedDecided : rows.filter(isDecided);
  const targets = scope.filter((r) => renotify || needsNotify(r));
  const acc = targets.filter((r) => r.status === "accepted").length;
  const rej = targets.length - acc;
  const changed = targets.filter((r) => r.notifiedAt && r.changedSinceNotified).length;
  const again = targets.filter((r) => r.notifiedAt && !r.changedSinceNotified).length;
  const undecided = rows.filter((r) => !isDecided(r)).length;

  return (
    <Dialog
      open={open}
      onClose={onClose}
      title="Notify authors"
      footer={
        <>
          <Button variant="secondary" onClick={onClose} disabled={notify.isPending}>
            Cancel
          </Button>
          <Button
            disabled={targets.length === 0}
            loading={notify.isPending}
            onClick={() =>
              notify.mutate(
                targets.map((r) => r.submissionId),
                { onSuccess: (res) => onDone(res.notified, res.skipped), onError },
              )
            }
          >
            <Mail className="size-4" aria-hidden /> Notify {plural(targets.length, "paper")}
          </Button>
        </>
      }
    >
      <div className="space-y-4 text-sm">
        <div className="grid grid-cols-2 gap-3">
          <div className="rounded-lg border border-success/25 bg-success-soft px-3 py-2">
            <span className="block text-xs font-medium uppercase tracking-wide text-success">Accepted</span>
            <span className="text-2xl font-semibold tabular-nums text-success">{acc}</span>
          </div>
          <div className="rounded-lg border border-danger/20 bg-danger-soft px-3 py-2">
            <span className="block text-xs font-medium uppercase tracking-wide text-danger">Rejected</span>
            <span className="text-2xl font-semibold tabular-nums text-danger">{rej}</span>
          </div>
        </div>
        {changed > 0 && <p className="text-[#8a6320]">{plural(changed, "paper has", "papers have")} a decision changed since the last notification.</p>}
        {again > 0 && <p className="text-muted">{plural(again, "paper was", "papers were")} already notified and will be notified again.</p>}
        <ul className="list-disc space-y-1 pl-5 text-muted">
          <li>
            The authors of each paper receive the decision email{authorsSeeReviews === true ? " including the reviews" : authorsSeeReviews === false ? " (reviews are not included; see Settings)" : " (with the reviews if the conference settings allow it)"}, and the
            decision becomes visible to them.
          </li>
          <li>Accepted papers automatically get their acceptance letter by email.</li>
          {undecided > 0 && <li>{plural(undecided, "undecided paper is", "undecided papers are")} not notified.</li>}
        </ul>
        <Checkbox label="Also re-notify papers that were already notified" checked={renotify} onChange={(e) => setRenotify(e.target.checked)} />
        {selectedDecided.length > 0 && (
          <Checkbox
            label={`Only the selected papers (${selectedDecided.length} decided)`}
            checked={onlySelected}
            onChange={(e) => setOnlySelected(e.target.checked)}
          />
        )}
        {targets.length === 0 && <Alert>Nobody to notify with these options.</Alert>}
      </div>
    </Dialog>
  );
}

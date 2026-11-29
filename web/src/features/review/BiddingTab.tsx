import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ChevronDown, Lock, Search } from "lucide-react";
import { ApiError } from "@/lib/api";
import { cn } from "@/lib/cn";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { EmptyState } from "@/components/ui/empty-state";
import { Field } from "@/components/ui/field";
import { Select } from "@/components/ui/select";
import { PlainText, QueryError } from "@/features/conference/components";
import { biddingPapersQuery, declareConflict, revKeys, setBid, type RevBidPaper, type RevHome, type RevPreference } from "./api";

export const PREFERENCE_LABELS: Record<RevPreference, string> = {
  eager: "Eager",
  willing: "Willing",
  pinch: "In a pinch",
  no: "Not willing",
};
const PREFERENCES: RevPreference[] = ["eager", "willing", "pinch", "no"];

const prefActive: Record<RevPreference, string> = {
  eager: "bg-success text-white border-success",
  willing: "bg-brand text-white border-brand",
  pinch: "bg-accent text-white border-accent",
  no: "bg-danger text-white border-danger",
};

export function BiddingTab({ h }: { h: RevHome }) {
  const q = useQuery(biddingPapersQuery(h.slug));
  const [search, setSearch] = useState("");
  const [onlyUnbid, setOnlyUnbid] = useState(false);
  const [topic, setTopic] = useState("");

  const papers = useMemo(() => q.data ?? [], [q.data]);
  const topics = useMemo(() => {
    const m = new Map<string, string>();
    papers.forEach((p) => p.topics.forEach((t) => m.set(t.id, t.name)));
    return [...m.entries()].sort((a, b) => a[1].localeCompare(b[1]));
  }, [papers]);

  const filtered = useMemo(() => {
    const s = search.trim().toLowerCase();
    return papers.filter((p) => {
      if (onlyUnbid && (p.myBid || p.conflict)) return false;
      if (topic && !p.topics.some((t) => t.id === topic)) return false;
      if (!s) return true;
      return (
        String(p.number) === s.replace(/^#/, "") ||
        p.title.toLowerCase().includes(s) ||
        p.abstract.toLowerCase().includes(s) ||
        p.keywords.some((k) => k.toLowerCase().includes(s))
      );
    });
  }, [papers, search, onlyUnbid, topic]);

  if (q.isPending) return <p className="text-sm text-muted">Loading papers…</p>;
  if (q.isError) return <QueryError error={q.error} />;

  const bidCount = papers.filter((p) => p.myBid).length;
  const anyAuthors = papers.some((p) => p.authors);

  return (
    <div className="space-y-5">
      <div className="space-y-3 text-sm">
        <p className="text-muted">
          Tell the chairs how much you would like to review each paper. Bids guide the assignment of papers to reviewers; they are not a promise.
          Declare a conflict of interest for papers by co-authors, colleagues at your institution, recent collaborators, students or advisors.
        </p>
        {!h.biddingOpen && (
          <Alert kind="info">
            Bidding is closed. You can still browse the papers and declare conflicts of interest, but bids can no longer be changed.
          </Alert>
        )}
        {h.blindReview === "double" && !anyAuthors && (
          <p className="flex items-center gap-1.5 text-muted">
            <Lock className="size-4" aria-hidden /> Double-blind review: author names are hidden.
          </p>
        )}
      </div>

      <div className="grid gap-3 sm:grid-cols-[1fr_14rem] sm:items-end">
        <div className="relative">
          <Field label="Search papers" placeholder="Title, keyword, abstract or #number" value={search} onChange={(e) => setSearch(e.target.value)} className="[&_input]:pl-9" />
          <Search className="pointer-events-none absolute bottom-3 left-3 size-4 text-muted" aria-hidden />
        </div>
        {topics.length > 0 && (
          <div className="space-y-1.5">
            <label htmlFor="bid-topic" className="block text-sm font-medium">
              Topic
            </label>
            <Select id="bid-topic" value={topic} onChange={(e) => setTopic(e.target.value)}>
              <option value="">All topics</option>
              {topics.map(([id, name]) => (
                <option key={id} value={id}>
                  {name}
                </option>
              ))}
            </Select>
          </div>
        )}
      </div>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <Checkbox label="Only papers without my bid" checked={onlyUnbid} onChange={(e) => setOnlyUnbid(e.target.checked)} />
        <p className="text-sm font-medium" aria-live="polite">
          You have bid on {bidCount} of {papers.length} paper{papers.length === 1 ? "" : "s"}.
        </p>
      </div>

      {papers.length === 0 ? (
        <EmptyState title="No papers yet">Submitted papers will appear here once authors submit them.</EmptyState>
      ) : filtered.length === 0 ? (
        <EmptyState title="No papers match your filters" />
      ) : (
        <div className="space-y-3">
          {filtered.map((p) => (
            <BidCard key={p.submissionId} p={p} h={h} />
          ))}
        </div>
      )}
    </div>
  );
}

function BidCard({ p, h }: { p: RevBidPaper; h: RevHome }) {
  const [open, setOpen] = useState(false);
  const abstractId = `abs-${p.submissionId}`;
  return (
    <Card className={cn("p-4 sm:p-5", p.conflict && "bg-paper/60")}>
      <div className="flex flex-wrap items-center gap-2 text-sm">
        <span className="font-semibold text-muted">#{p.number}</span>
        {p.track && <Badge tone="brand">{p.track.name}</Badge>}
        {p.assigned && <Badge tone="success">Assigned to you</Badge>}
        {p.conflict && <Badge tone="danger">Conflict of interest</Badge>}
      </div>
      <h3 className="mt-1.5 break-words text-lg font-semibold leading-snug">{p.title}</h3>
      {p.authors && p.authors.length > 0 && (
        <p className="mt-1 text-sm text-muted">
          {p.authors.map((a) => [a.name, a.affiliation].filter(Boolean).join(" (") + (a.affiliation ? ")" : "")).join("; ")}
        </p>
      )}
      {(p.topics.length > 0 || p.keywords.length > 0) && (
        <div className="mt-2 flex flex-wrap gap-1.5">
          {p.topics.map((t) => (
            <Badge key={t.id}>{t.name}</Badge>
          ))}
          {p.keywords.map((k) => (
            <span key={k} className="text-xs text-muted">
              {k}
            </span>
          ))}
        </div>
      )}
      <button
        type="button"
        aria-expanded={open}
        aria-controls={abstractId}
        onClick={() => setOpen((o) => !o)}
        className="mt-2 inline-flex items-center gap-1 text-sm font-medium text-brand hover:underline"
      >
        <ChevronDown className={cn("size-4 transition-transform", open && "rotate-180")} aria-hidden />
        {open ? "Hide abstract" : "Show abstract"}
      </button>
      <div id={abstractId} hidden={!open}>
        {open && <PlainText text={p.abstract} className="mt-2 text-sm leading-relaxed" />}
      </div>
      <div className="mt-4 space-y-3 border-t border-line pt-3">
        <BidControl p={p} h={h} />
        <ConflictControl p={p} h={h} />
      </div>
    </Card>
  );
}

function BidControl({ p, h }: { p: RevBidPaper; h: RevHome }) {
  const qc = useQueryClient();
  const key = revKeys.papers(h.slug);
  const [error, setError] = useState<string | null>(null);
  const bid = useMutation({
    mutationFn: (pref: RevPreference | null) => setBid(h.slug, p.submissionId, pref),
    onMutate: async (pref) => {
      setError(null);
      await qc.cancelQueries({ queryKey: key });
      const prev = qc.getQueryData<RevBidPaper[]>(key);
      qc.setQueryData<RevBidPaper[]>(key, (list) => list?.map((x) => (x.submissionId === p.submissionId ? { ...x, myBid: pref } : x)));
      return { prev };
    },
    onError: (e, _v, ctx) => {
      if (ctx?.prev) qc.setQueryData(key, ctx.prev);
      setError(e instanceof ApiError ? e.message : "Could not save your bid. Please try again.");
    },
    onSettled: () => qc.invalidateQueries({ queryKey: key }),
  });
  const disabled = !h.biddingOpen || p.conflict;
  const groupLabel = `Your preference for paper #${p.number}`;
  return (
    <div>
      <div className="flex flex-wrap items-center gap-2">
        <span className="text-sm font-medium" aria-hidden>
          Preference
        </span>
        <div role="radiogroup" aria-label={groupLabel} className="flex flex-wrap gap-1">
          {PREFERENCES.map((pref) => {
            const active = p.myBid === pref;
            return (
              <button
                key={pref}
                type="button"
                role="radio"
                aria-checked={active}
                disabled={disabled}
                onClick={() => bid.mutate(active ? null : pref)}
                className={cn(
                  "h-8 rounded-md border px-2.5 text-xs font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-60 sm:text-sm",
                  active ? prefActive[pref] : "border-line bg-surface text-ink hover:bg-paper",
                )}
              >
                {PREFERENCE_LABELS[pref]}
              </button>
            );
          })}
          {p.myBid && !disabled && (
            <button type="button" onClick={() => bid.mutate(null)} className="h-8 px-2 text-xs text-muted hover:text-ink sm:text-sm">
              Clear
            </button>
          )}
        </div>
      </div>
      {error && <p className="mt-1 text-sm text-danger">{error}</p>}
    </div>
  );
}

function ConflictControl({ p, h }: { p: RevBidPaper; h: RevHome }) {
  const qc = useQueryClient();
  const [editing, setEditing] = useState(false);
  const [reason, setReason] = useState(p.conflictReason ?? "");
  const [error, setError] = useState<string | null>(null);
  const save = useMutation({
    mutationFn: ({ conflict, reason }: { conflict: boolean; reason: string }) => declareConflict(h.slug, p.submissionId, conflict, reason),
    onSuccess: () => {
      setEditing(false);
      qc.invalidateQueries({ queryKey: revKeys.all });
    },
    onError: (e) => setError(e instanceof ApiError ? e.message : "Could not save. Please try again."),
  });

  if (p.conflict && !p.conflictEditable) {
    return (
      <p className="flex flex-wrap items-center gap-2 text-sm">
        <Badge tone="neutral">
          <Lock className="mr-1 size-3" aria-hidden /> Conflict set by the chairs
        </Badge>
        {p.conflictReason && <span className="text-muted">{p.conflictReason}</span>}
      </p>
    );
  }

  return (
    <div className="space-y-2">
      <Checkbox
        toggle
        label="I have a conflict of interest"
        description={p.conflict && p.conflictReason ? `Reason: ${p.conflictReason}` : undefined}
        checked={p.conflict || editing}
        disabled={save.isPending}
        onChange={(e) => {
          setError(null);
          if (e.target.checked) setEditing(true);
          else if (editing) setEditing(false);
          else save.mutate({ conflict: false, reason: "" });
        }}
      />
      {editing && !p.conflict && (
        <div className="space-y-2 pl-12">
          <Field label="Reason (optional, visible to the chairs)" value={reason} onChange={(e) => setReason(e.target.value)} placeholder="e.g. co-author in the last 3 years" />
          {p.assigned && <p className="text-sm text-[#8a6320]">Declaring a conflict removes your assignment to this paper.</p>}
          <div className="flex gap-2">
            <Button className="h-8 px-3" loading={save.isPending} onClick={() => save.mutate({ conflict: true, reason: reason.trim() })}>
              Declare conflict
            </Button>
            <Button className="h-8 px-3" variant="ghost" onClick={() => setEditing(false)} disabled={save.isPending}>
              Cancel
            </Button>
          </div>
        </div>
      )}
      {error && <p className="text-sm text-danger">{error}</p>}
    </div>
  );
}

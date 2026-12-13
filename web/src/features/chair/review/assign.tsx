import { useId, useState } from "react";
import { UserPlus } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Select } from "@/components/ui/select";
import type { AssignmentConflict, RevAssignmentData, RevAssignmentRef, RevPreference, RevReviewerInfo } from "./api";
import { CONFLICT_SOURCE_LABELS, PREFERENCE_ICONS, PREFERENCE_LABELS } from "./labels";

/** Lookup tables over the assignment data, built once per fetch (O(bids + conflicts + assignments)). */
export interface AssignmentIndex {
  reviewers: Map<string, RevReviewerInfo>;
  bids: Map<string, Map<string, RevPreference>>; // paper -> reviewer -> pref
  conflicts: Map<string, Map<string, AssignmentConflict>>; // paper -> user -> conflict
  assignments: Map<string, RevAssignmentRef[]>; // paper -> assignments
  positiveBids: Map<string, number>; // paper -> eager/willing count
  reviewerBids: Map<string, { eager: number; willing: number; pinch: number; no: number }>;
}

function push<K, V>(m: Map<K, V[]>, k: K, v: V) {
  const list = m.get(k);
  if (list) list.push(v);
  else m.set(k, [v]);
}

export function buildIndex(d: RevAssignmentData): AssignmentIndex {
  const idx: AssignmentIndex = {
    reviewers: new Map(d.reviewers.map((r) => [r.userId, r])),
    bids: new Map(),
    conflicts: new Map(),
    assignments: new Map(),
    positiveBids: new Map(),
    reviewerBids: new Map(),
  };
  for (const b of d.bids) {
    let m = idx.bids.get(b.submissionId);
    if (!m) idx.bids.set(b.submissionId, (m = new Map()));
    m.set(b.reviewerId, b.preference);
    if (b.preference === "eager" || b.preference === "willing") idx.positiveBids.set(b.submissionId, (idx.positiveBids.get(b.submissionId) ?? 0) + 1);
    let rb = idx.reviewerBids.get(b.reviewerId);
    if (!rb) idx.reviewerBids.set(b.reviewerId, (rb = { eager: 0, willing: 0, pinch: 0, no: 0 }));
    rb[b.preference]++;
  }
  for (const c of d.conflicts) {
    let m = idx.conflicts.get(c.submissionId);
    if (!m) idx.conflicts.set(c.submissionId, (m = new Map()));
    m.set(c.userId, c);
  }
  for (const a of d.assignments) push(idx.assignments, a.submissionId, a);
  return idx;
}

export interface ReviewerOption {
  reviewer: RevReviewerInfo;
  pref: RevPreference | null;
  topicMatches: number;
  conflict: AssignmentConflict | null;
  assigned: boolean;
  declined?: boolean;
  full: boolean;
}

const prefRank: Record<RevPreference, number> = { eager: 0, willing: 1, pinch: 2, no: 4 };

/** Candidate reviewers for one paper, best first (computed on demand, O(reviewers)). */
export function reviewerOptions(idx: AssignmentIndex, paper: { submissionId: string; topicIds: string[] }): ReviewerOption[] {
  const bids = idx.bids.get(paper.submissionId);
  const conflicts = idx.conflicts.get(paper.submissionId);
  const assigned = new Set((idx.assignments.get(paper.submissionId) ?? []).filter((a) => a.status !== "declined").map((a) => a.reviewerId));
  const declined = new Set((idx.assignments.get(paper.submissionId) ?? []).filter((a) => a.status === "declined").map((a) => a.reviewerId));
  const topics = new Set(paper.topicIds);
  const out: ReviewerOption[] = [];
  for (const r of idx.reviewers.values()) {
    out.push({
      reviewer: r,
      pref: bids?.get(r.userId) ?? null,
      topicMatches: r.topicIds.reduce((n, t) => n + (topics.has(t) ? 1 : 0), 0),
      conflict: conflicts?.get(r.userId) ?? null,
      assigned: assigned.has(r.userId),
      declined: declined.has(r.userId),
      full: r.maxReviews !== null && r.maxReviews !== undefined && r.load >= r.maxReviews,
    });
  }
  const rank = (o: ReviewerOption) => (o.conflict || o.assigned ? 9 : o.pref ? prefRank[o.pref] : 3);
  return out.sort(
    (a, b) => rank(a) - rank(b) || Number(a.full) - Number(b.full) || b.topicMatches - a.topicMatches || a.reviewer.load - b.reviewer.load || a.reviewer.name.localeCompare(b.reviewer.name),
  );
}

export function loadText(r: RevReviewerInfo): string {
  return r.maxReviews !== null && r.maxReviews !== undefined ? `${r.load}/${r.maxReviews}` : `${r.load}`;
}

export function optionLabel(o: ReviewerOption): string {
  const parts = [o.reviewer.name];
  parts.push(o.pref ? `${PREFERENCE_ICONS[o.pref]} ${PREFERENCE_LABELS[o.pref]}` : "no bid");
  if (o.topicMatches > 0) parts.push(`${o.topicMatches} ${o.topicMatches === 1 ? "topic" : "topics"}`);
  parts.push(`load ${loadText(o.reviewer)}${o.full ? " (full)" : ""}`);
  if (o.conflict) parts.push(`conflict: ${o.conflict.reason || CONFLICT_SOURCE_LABELS[o.conflict.source] || o.conflict.source}`);
  else if (o.assigned) parts.push("already assigned");
  else if (o.declined) parts.push("declined earlier, will be re-invited");
  return parts.join(" · ");
}

/** Select + button to assign one more reviewer to a paper. */
export function AddReviewerControl({
  idx,
  paper,
  onAdd,
  busy,
  autoFocus,
  onCancel,
}: {
  idx: AssignmentIndex;
  paper: { submissionId: string; number: number; topicIds: string[] };
  onAdd: (reviewerId: string) => void;
  busy?: boolean;
  autoFocus?: boolean;
  onCancel?: () => void;
}) {
  const id = useId();
  const [value, setValue] = useState("");
  const options = reviewerOptions(idx, paper);
  const available = options.filter((o) => !o.conflict && !o.assigned);
  const unavailable = options.filter((o) => o.conflict || o.assigned);
  return (
    <form
      className="flex flex-col gap-2 sm:flex-row sm:items-center"
      onSubmit={(e) => {
        e.preventDefault();
        if (value) onAdd(value);
      }}
    >
      <label htmlFor={id} className="sr-only">
        Reviewer to add to paper {paper.number}
      </label>
      <Select id={id} value={value} onChange={(e) => setValue(e.target.value)} className="min-w-0 flex-1" autoFocus={autoFocus}>
        <option value="">Choose a reviewer…</option>
        {available.length > 0 && (
          <optgroup label="Available">
            {available.map((o) => (
              <option key={o.reviewer.userId} value={o.reviewer.userId}>
                {optionLabel(o)}
              </option>
            ))}
          </optgroup>
        )}
        {unavailable.length > 0 && (
          <optgroup label="Conflicted or assigned">
            {unavailable.map((o) => (
              <option key={o.reviewer.userId} value={o.reviewer.userId} disabled>
                {optionLabel(o)}
              </option>
            ))}
          </optgroup>
        )}
      </Select>
      <div className="flex gap-2">
        <Button type="submit" variant="secondary" disabled={!value} loading={busy} className="h-10 flex-1 sm:flex-none">
          <UserPlus className="size-4" aria-hidden /> Assign
        </Button>
        {onCancel && (
          <Button type="button" variant="ghost" onClick={onCancel}>
            Cancel
          </Button>
        )}
      </div>
    </form>
  );
}

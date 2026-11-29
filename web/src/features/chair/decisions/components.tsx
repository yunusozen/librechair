import type { ReactNode } from "react";
import { AlertTriangle, BellRing, StickyNote } from "lucide-react";
import { cn } from "@/lib/cn";
import { Badge } from "@/components/ui/badge";
import { type DecisionValue, type SubDecisionRow, decisionOf, isDecided, shortDate } from "./api";

export const DECISION_LABELS: Record<DecisionValue, string> = {
  submitted: "Undecided",
  accepted: "Accept",
  rejected: "Reject",
};

export function DecisionBadge({ row }: { row: SubDecisionRow }) {
  const d = decisionOf(row);
  if (row.status === "withdrawn") return <Badge>Withdrawn</Badge>;
  return <Badge tone={d === "accepted" ? "success" : d === "rejected" ? "danger" : "neutral"}>{DECISION_LABELS[d]}</Badge>;
}

/** "Notified 3 Dec" / "Not notified" / "Changed since notified" (amber). */
export function NotifiedBadge({ row, tz }: { row: SubDecisionRow; tz: string }) {
  if (row.notifiedAt && row.changedSinceNotified)
    return (
      <Badge tone="accent" className="gap-1">
        <AlertTriangle className="size-3" aria-hidden /> Changed since notified
      </Badge>
    );
  if (row.notifiedAt)
    return (
      <Badge tone="brand" className="gap-1">
        <BellRing className="size-3" aria-hidden /> Notified {shortDate(row.notifiedAt, tz)}
      </Badge>
    );
  return <Badge className={cn(!isDecided(row) && "opacity-70")}>Not notified</Badge>;
}

export function NoteIndicator({ note }: { note: string }) {
  if (!note.trim()) return null;
  return (
    <span className="inline-flex items-center gap-1 text-xs text-brand" title={note}>
      <StickyNote className="size-3.5" aria-hidden />
      <span>Note</span>
      <span className="sr-only">: {note}</span>
    </span>
  );
}

const segTone: Record<DecisionValue, string> = {
  accepted: "bg-success text-white",
  rejected: "bg-danger text-white",
  submitted: "bg-ink/80 text-white",
};

/** Accept / Reject / Undecided segmented control. */
export function DecisionControl({
  value,
  onChange,
  disabled,
  paperLabel,
}: {
  value: DecisionValue;
  onChange: (v: DecisionValue) => void;
  disabled?: boolean;
  paperLabel: string;
}) {
  const opts: DecisionValue[] = ["accepted", "rejected", "submitted"];
  return (
    <div role="group" aria-label={`Decision for ${paperLabel}`} className={cn("inline-flex overflow-hidden rounded-md border border-line bg-surface", disabled && "opacity-60")}>
      {opts.map((o, i) => {
        const active = value === o;
        return (
          <button
            key={o}
            type="button"
            aria-pressed={active}
            disabled={disabled}
            onClick={() => !active && onChange(o)}
            className={cn(
              "h-8 whitespace-nowrap px-2.5 text-xs font-medium transition-colors disabled:cursor-not-allowed",
              i > 0 && "border-l border-line",
              active ? segTone[o] : "text-muted hover:bg-paper hover:text-ink",
            )}
          >
            {DECISION_LABELS[o]}
          </button>
        );
      })}
    </div>
  );
}

/** Bare checkbox for row selection (label is screen-reader only). */
export function RowCheck({ checked, onChange, label, indeterminate, disabled }: { checked: boolean; onChange: (v: boolean) => void; label: string; indeterminate?: boolean; disabled?: boolean }) {
  return (
    <input
      type="checkbox"
      aria-label={label}
      checked={checked}
      disabled={disabled}
      ref={(el) => {
        if (el) el.indeterminate = !!indeterminate && !checked;
      }}
      onClick={(e) => e.stopPropagation()}
      onChange={(e) => onChange(e.target.checked)}
      className="size-4 cursor-pointer rounded border-line accent-brand disabled:cursor-not-allowed"
    />
  );
}

/** Sticky bar shown while rows are selected. */
export function SelectionBar({ count, onClear, children }: { count: number; onClear: () => void; children: ReactNode }) {
  if (count === 0) return null;
  return (
    <div className="sticky top-2 z-20 flex flex-wrap items-center gap-2 rounded-lg border border-brand/20 bg-brand-soft px-3 py-2 shadow-sm" role="region" aria-label="Bulk actions">
      <span className="mr-1 text-sm font-medium text-brand" aria-live="polite">
        {count} selected
      </span>
      {children}
      <button type="button" onClick={onClear} className="ml-auto text-sm text-muted hover:text-ink hover:underline">
        Clear selection
      </button>
    </div>
  );
}

/** Small toggle-able selection helper. */
export function toggleIn(set: Set<string>, id: string, on: boolean): Set<string> {
  const next = new Set(set);
  if (on) next.add(id);
  else next.delete(id);
  return next;
}

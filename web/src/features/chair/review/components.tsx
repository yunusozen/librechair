import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { Bell, CheckCircle2, Search, X } from "lucide-react";
import { formatInstant } from "@/lib/dates";
import { cn } from "@/lib/cn";
import type { RevReviewerChip } from "./api";
import { ASSIGNMENT_STATUS_LABELS, overallText } from "./labels";

type ChipTone = "pending" | "accepted" | "completed" | "declined" | "overdue";

export function chipTone(c: Pick<RevReviewerChip, "status" | "overdue" | "reviewStatus">): ChipTone {
  if (c.status === "declined") return "declined";
  if (c.status === "completed" || c.reviewStatus === "submitted") return "completed";
  if (c.overdue) return "overdue";
  return c.status === "accepted" ? "accepted" : "pending";
}

const toneClass: Record<ChipTone, string> = {
  pending: "border-line bg-paper text-muted",
  accepted: "border-brand/20 bg-brand-soft text-brand",
  completed: "border-success/25 bg-success-soft text-success",
  declined: "border-line bg-surface text-muted line-through decoration-1",
  overdue: "border-danger/25 bg-danger-soft text-danger",
};

const toneLabel: Record<ChipTone, string> = {
  pending: "pending",
  accepted: "accepted",
  completed: "review submitted",
  declined: "declined",
  overdue: "overdue",
};

/** Whether a reminder makes sense for this assignment. */
export function canRemind(c: RevReviewerChip): boolean {
  return c.status !== "declined" && c.status !== "completed" && c.reviewStatus !== "submitted";
}

export function chipDescription(c: RevReviewerChip, tz: string): string {
  const parts = [`${c.name}: ${toneLabel[chipTone(c)]}`];
  if (c.reviewStatus === "draft") parts.push("draft saved");
  if (c.overallScore !== null && c.overallScore !== undefined) parts.push(`overall ${overallText(c.overallScore)}`);
  if (c.dueAt) parts.push(`due ${formatInstant(c.dueAt, tz)}`);
  const n = c.reminderCount;
  if (n !== undefined) parts.push(n === 0 ? "no reminders sent" : `${n} ${n === 1 ? "reminder" : "reminders"} sent`);
  return parts.join(", ");
}

/** Coloured reviewer name with status, due date and reminder count in the tooltip / accessible name. */
export function ReviewerChip({ chip, tz, actions, className }: { chip: RevReviewerChip; tz: string; actions?: ReactNode; className?: string }) {
  const tone = chipTone(chip);
  const desc = chipDescription(chip, tz);
  return (
    <span className={cn("inline-flex max-w-full items-center gap-1 rounded-full border py-0.5 pl-2 text-xs font-medium", actions ? "pr-0.5" : "pr-2", toneClass[tone], className)}>
      <span className="truncate" title={desc}>
        <span aria-hidden>{chip.name}</span>
        <span className="sr-only">{desc}</span>
      </span>
      {actions}
    </span>
  );
}

/** Tiny round icon button used inside chips. */
export function ChipButton({ label, onClick, children, disabled }: { label: string; onClick: () => void; children: ReactNode; disabled?: boolean }) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      disabled={disabled}
      onClick={(e) => {
        e.stopPropagation();
        onClick();
      }}
      className="relative z-10 grid size-5 shrink-0 place-items-center rounded-full hover:bg-ink/10 disabled:opacity-50"
    >
      {children}
    </button>
  );
}

export function RemindChipButton({ chip, onRemind, busy }: { chip: RevReviewerChip; onRemind: (c: RevReviewerChip) => void; busy?: boolean }) {
  return (
    <ChipButton label={`Send reminder to ${chip.name}`} onClick={() => onRemind(chip)} disabled={busy}>
      <Bell className="size-3" aria-hidden />
    </ChipButton>
  );
}

export function RemoveChipButton({ name, onRemove, busy }: { name: string; onRemove: () => void; busy?: boolean }) {
  return (
    <ChipButton label={`Remove ${name}`} onClick={onRemove} disabled={busy}>
      <X className="size-3" aria-hidden />
    </ChipButton>
  );
}

export function ChipLegend() {
  const items: ChipTone[] = ["pending", "accepted", "completed", "overdue", "declined"];
  return (
    <ul className="flex flex-wrap gap-2 text-xs" aria-label="Reviewer status colours">
      {items.map((t) => (
        <li key={t} className={cn("rounded-full border px-2 py-0.5 font-medium", toneClass[t])}>
          {t === "completed" ? "Submitted" : t === "overdue" ? "Overdue" : ASSIGNMENT_STATUS_LABELS[t]}
        </li>
      ))}
    </ul>
  );
}

/** "2 / 3 submitted" with a small bar. */
export function Progress({ done, target, className }: { done: number; target: number; className?: string }) {
  const pct = target > 0 ? Math.min(100, Math.round((done / target) * 100)) : 0;
  return (
    <div className={cn("min-w-28", className)}>
      <span className="text-sm tabular-nums">
        {done} / {target} <span className="text-muted">submitted</span>
      </span>
      <div className="mt-1 h-1.5 w-full overflow-hidden rounded-full bg-paper ring-1 ring-line" role="progressbar" aria-valuemin={0} aria-valuemax={target} aria-valuenow={done} aria-label={`${done} of ${target} reviews submitted`}>
        <div className={cn("h-full rounded-full", done >= target && target > 0 ? "bg-success" : "bg-brand")} style={{ width: `${pct}%` }} />
      </div>
    </div>
  );
}

export function StatTile({ label, value, hint, tone }: { label: string; value: ReactNode; hint?: ReactNode; tone?: "danger" | "success" }) {
  return (
    <div className="rounded-lg border border-line bg-surface px-4 py-3">
      <dt className="text-xs font-medium uppercase tracking-wide text-muted">{label}</dt>
      <dd className={cn("mt-1 text-2xl font-semibold tabular-nums", tone === "danger" && "text-danger", tone === "success" && "text-success")}>{value}</dd>
      {hint && <dd className="text-xs text-muted">{hint}</dd>}
    </div>
  );
}

export function SearchBox({ value, onChange, placeholder, label }: { value: string; onChange: (v: string) => void; placeholder: string; label: string }) {
  return (
    <div className="relative">
      <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted" aria-hidden />
      <input
        type="search"
        value={value}
        onChange={(e) => onChange(e.target.value)}
        placeholder={placeholder}
        aria-label={label}
        className="block h-10 w-full rounded-md border border-line bg-surface pl-9 pr-3 text-sm placeholder:text-muted/70 focus:border-brand focus:outline-none focus:ring-2 focus:ring-brand/20"
      />
    </div>
  );
}

/** Toast-like confirmation: a short message pinned to the bottom of the viewport that fades after a few seconds. */
export function useToast() {
  const [msg, setMsg] = useState<{ text: string; kind: "success" | "error"; id: number } | null>(null);
  const timer = useRef<number | undefined>(undefined);
  const show = useCallback((text: string, kind: "success" | "error" = "success") => {
    window.clearTimeout(timer.current);
    setMsg({ text, kind, id: Date.now() });
    timer.current = window.setTimeout(() => setMsg(null), 4500);
  }, []);
  useEffect(() => () => window.clearTimeout(timer.current), []);
  const node = (
    <div aria-live="polite" role="status" className="pointer-events-none fixed inset-x-4 bottom-4 z-50 flex justify-center sm:inset-x-auto sm:right-6">
      {msg && (
        <div
          key={msg.id}
          className={cn(
            "pointer-events-auto flex max-w-md items-start gap-2 rounded-lg border px-4 py-3 text-sm shadow-lg",
            msg.kind === "success" ? "border-success/25 bg-success-soft text-success" : "border-danger/25 bg-danger-soft text-danger",
          )}
        >
          <CheckCircle2 className="mt-0.5 size-4 shrink-0" aria-hidden />
          <span className="min-w-0">{msg.text}</span>
          <button type="button" onClick={() => setMsg(null)} className="ml-1 rounded p-0.5 hover:bg-ink/10" aria-label="Dismiss">
            <X className="size-3.5" aria-hidden />
          </button>
        </div>
      )}
    </div>
  );
  return { show, node };
}

/** Segmented sort control. */
export function SortSelect<T extends string>({ value, onChange, options, id }: { value: T; onChange: (v: T) => void; options: { value: T; label: string }[]; id: string }) {
  return (
    <div className="flex items-center gap-2">
      <label htmlFor={id} className="whitespace-nowrap text-sm text-muted">
        Sort by
      </label>
      <div className="relative">
        <select
          id={id}
          value={value}
          onChange={(e) => onChange(e.target.value as T)}
          className="block h-9 appearance-none rounded-md border border-line bg-surface pl-3 pr-8 text-sm focus:border-brand focus:outline-none focus:ring-2 focus:ring-brand/20"
        >
          {options.map((o) => (
            <option key={o.value} value={o.value}>
              {o.label}
            </option>
          ))}
        </select>
        <span className="pointer-events-none absolute right-2.5 top-1/2 -translate-y-1/2 text-xs text-muted" aria-hidden>
          ▾
        </span>
      </div>
    </div>
  );
}

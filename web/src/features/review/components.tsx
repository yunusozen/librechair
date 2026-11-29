import { useState, type ReactNode } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useParams } from "@tanstack/react-router";
import { Clock } from "lucide-react";
import { ApiError } from "@/lib/api";
import { formatInstant } from "@/lib/dates";
import { cn } from "@/lib/cn";
import { Alert } from "@/components/ui/alert";
import { Badge, type BadgeTone } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { TextareaField } from "@/components/ui/textarea";
import { respondToAssignment, revKeys, type RevAssignmentStatus, type RevAssignmentSummary, type RevReviewState } from "./api";

/** Reads one path parameter of the current route (non-strict, works from any route). */
export function useRouteParam(name: string): string {
  const params = useParams({ strict: false }) as Record<string, string | undefined>;
  return params[name] ?? "";
}

export const ASSIGNMENT_STATUS_LABELS: Record<RevAssignmentStatus, string> = {
  pending: "Awaiting response",
  accepted: "Accepted",
  declined: "Declined",
  completed: "Completed",
};

const assignmentTones: Record<RevAssignmentStatus, BadgeTone> = {
  pending: "accent",
  accepted: "brand",
  declined: "neutral",
  completed: "success",
};

export function AssignmentStatusBadge({ status }: { status: RevAssignmentStatus }) {
  return <Badge tone={assignmentTones[status]}>{ASSIGNMENT_STATUS_LABELS[status]}</Badge>;
}

export const REVIEW_STATE_LABELS: Record<RevReviewState, string> = {
  none: "Not started",
  draft: "Draft",
  submitted: "Submitted",
};

const reviewTones: Record<RevReviewState, BadgeTone> = { none: "neutral", draft: "brand", submitted: "success" };

export function ReviewStateBadge({ state }: { state: RevReviewState }) {
  return <Badge tone={reviewTones[state]}>Review: {REVIEW_STATE_LABELS[state]}</Badge>;
}

/** "due in 5 days" / "due today" / "overdue by 2 days"; `done` suppresses urgency. */
export function dueInfo(iso: string | null | undefined, done: boolean, now = Date.now()): { text: string; tone: "muted" | "ok" | "soon" | "overdue" } | null {
  if (!iso) return null;
  if (done) return { text: "", tone: "muted" };
  const diff = new Date(iso).getTime() - now;
  const day = 86_400_000;
  if (diff < 0) {
    const days = Math.floor(-diff / day);
    return { text: days >= 1 ? `overdue by ${days} day${days === 1 ? "" : "s"}` : "overdue", tone: "overdue" };
  }
  if (diff < day) {
    const hours = Math.max(1, Math.ceil(diff / 3_600_000));
    return { text: `due in ${hours} hour${hours === 1 ? "" : "s"}`, tone: "soon" };
  }
  const days = Math.floor(diff / day);
  return { text: `due in ${days} day${days === 1 ? "" : "s"}`, tone: days <= 3 ? "soon" : "ok" };
}

/** "Due 15 March 2027, 23:59 GMT+3 · due in 5 days" */
export function DueLine({ a, timeZone, className }: { a: Pick<RevAssignmentSummary, "dueAt" | "status" | "reviewStatus">; timeZone: string; className?: string }) {
  if (!a.dueAt) return null;
  const done = a.reviewStatus === "submitted" || a.status === "declined" || a.status === "completed";
  const info = dueInfo(a.dueAt, done);
  return (
    <p className={cn("flex items-start gap-1.5 text-sm", className)}>
      <Clock className="mt-0.5 size-4 shrink-0 text-muted" aria-hidden />
      <span>
        <span className="text-muted">Due </span>
        {formatInstant(a.dueAt, timeZone)}
        {info && info.text && (
          <span
            className={cn(
              "font-medium",
              info.tone === "overdue" && "text-danger",
              info.tone === "soon" && "text-[#8a6320]",
              info.tone === "ok" && "text-success",
            )}
          >
            {" · "}
            {info.text}
          </span>
        )}
      </span>
    </p>
  );
}

/** Accept / decline mutation; invalidates every reviewer query. */
export function useRespond(assignmentId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ accept, reason }: { accept: boolean; reason: string }) => respondToAssignment(assignmentId, accept, reason),
    onSuccess: () => qc.invalidateQueries({ queryKey: revKeys.all }),
  });
}

/** Accept + Decline buttons for a pending assignment (decline asks for a reason). */
export function RespondButtons({ assignment, size = "md" }: { assignment: RevAssignmentSummary; size?: "sm" | "md" }) {
  const respond = useRespond(assignment.id);
  const [declineOpen, setDeclineOpen] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const btn = size === "sm" ? "h-8 px-3" : undefined;
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap gap-2">
        <Button
          className={btn}
          loading={respond.isPending && respond.variables?.accept}
          disabled={respond.isPending}
          onClick={() => {
            setError(null);
            respond.mutate({ accept: true, reason: "" }, { onError: (e) => setError(e instanceof ApiError ? e.message : "Network error. Please try again.") });
          }}
        >
          Accept
        </Button>
        <Button className={btn} variant="secondary" disabled={respond.isPending} onClick={() => setDeclineOpen(true)}>
          Decline
        </Button>
      </div>
      {error && <Alert kind="error">{error}</Alert>}
      {declineOpen && <DeclineDialog assignment={assignment} onClose={() => setDeclineOpen(false)} />}
    </div>
  );
}

function DeclineDialog({ assignment, onClose }: { assignment: RevAssignmentSummary; onClose: () => void }) {
  const respond = useRespond(assignment.id);
  const [reason, setReason] = useState("");
  const [error, setError] = useState<string | null>(null);
  const submit = () => {
    if (!reason.trim()) {
      setError("Please give a short reason for the chairs.");
      return;
    }
    respond.mutate(
      { accept: false, reason: reason.trim() },
      {
        onSuccess: onClose,
        onError: (e) => setError(e instanceof ApiError ? (e.fields.reason ?? e.message) : "Network error. Please try again."),
      },
    );
  };
  return (
    <Dialog
      open
      onClose={() => !respond.isPending && onClose()}
      title={`Decline paper #${assignment.number}?`}
      description="The chairs will be notified and may assign the paper to someone else."
      footer={
        <>
          <Button variant="secondary" onClick={onClose} disabled={respond.isPending}>
            Cancel
          </Button>
          <Button variant="danger" loading={respond.isPending} onClick={submit}>
            Decline assignment
          </Button>
        </>
      }
    >
      <div className="space-y-3">
        <p className="text-sm">“{assignment.title}”</p>
        <TextareaField
          label="Reason"
          required
          rows={3}
          value={reason}
          error={error ?? undefined}
          placeholder="e.g. outside my expertise, conflict of interest, no time before the deadline"
          onChange={(e) => {
            setReason(e.target.value);
            setError(null);
          }}
        />
      </div>
    </Dialog>
  );
}

/** Small titled section used on reviewer pages. */
export function Section({ title, description, children, className, id }: { title: string; description?: ReactNode; children: ReactNode; className?: string; id?: string }) {
  return (
    <section className={className} aria-labelledby={id}>
      <h2 id={id} className="text-xl font-semibold">
        {title}
      </h2>
      {description && <p className="mt-1 text-sm text-muted">{description}</p>}
      <div className="mt-3">{children}</div>
    </section>
  );
}

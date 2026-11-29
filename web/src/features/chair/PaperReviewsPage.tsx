import { useMemo, useState, type ReactNode } from "react";
import { Link } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { AlertTriangle, ArrowLeft, Bell, ExternalLink, Lock, MessageSquare, ShieldAlert, Sparkles, Trash2, UserMinus, Users } from "lucide-react";
import { formatInstant, formatTimestamp, isoToLocalInput, localInputToIso } from "@/lib/dates";
import { cn } from "@/lib/cn";
import { Alert } from "@/components/ui/alert";
import { Badge, type BadgeTone } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardBody } from "@/components/ui/card";
import { ConfirmDialog } from "@/components/ui/dialog";
import { EmptyState } from "@/components/ui/empty-state";
import { Field } from "@/components/ui/field";
import { SelectField } from "@/components/ui/select";
import { PageSpinner } from "@/components/ui/spinner";
import { TextareaField } from "@/components/ui/textarea";
import { QueryError } from "@/features/conference/components";
import { useManagedSlug } from "./ManageLayout";
import {
  assignmentDataQuery,
  chairPaperQuery,
  discussionQuery,
  errorText,
  isReviewSubmittedError,
  reviewPaths,
  useAssign,
  usePostComment,
  useRemind,
  useRouteParam,
  useSetConflict,
  useUnassign,
  useUpdateDue,
  type RevChairPaper,
  type RevReview,
  type RevReviewerChip,
} from "./review/api";
import { AddReviewerControl, buildIndex } from "./review/assign";
import { Progress, canRemind, chipTone, useToast } from "./review/components";
import { ASSIGNMENT_STATUS_LABELS, CONFLICT_SOURCE_LABELS, CONTROVERSIAL_SPREAD, CRITERIA, formatScore, signed } from "./review/labels";

type Assignment = RevChairPaper["assignments"][number];

/** /conferences/$slug/manage/reviews/$submissionId */
export function PaperReviewsPage() {
  const slug = useManagedSlug();
  const submissionId = useRouteParam("submissionId");
  const q = useQuery(chairPaperQuery(slug, submissionId));
  const toast = useToast();

  if (q.isPending) return <PageSpinner />;
  if (q.isError)
    return (
      <div className="space-y-4">
        <BackLink slug={slug} />
        <QueryError error={q.error} notFound="This paper does not exist or was withdrawn." />
      </div>
    );
  const d = q.data;
  const p = d.paper;

  return (
    <div className="space-y-6">
      <BackLink slug={slug} />
      <header className="space-y-2">
        <div className="flex flex-wrap items-center gap-2 text-sm">
          <span className="font-medium tabular-nums text-muted">#{p.number}</span>
          {p.track && <Badge tone="brand">{p.track.name}</Badge>}
          {p.status && p.status !== "submitted" && <Badge>{p.status}</Badge>}
        </div>
        <h2 className="break-words text-2xl font-semibold">{p.title}</h2>
        {d.authorNames && <p className="text-muted">{d.authorNames}</p>}
        {p.topics.length > 0 && (
          <ul className="flex flex-wrap gap-1.5" aria-label="Topics">
            {p.topics.map((t) => (
              <li key={t.id}>
                <Badge>{t.name}</Badge>
              </li>
            ))}
          </ul>
        )}
        <Link to={reviewPaths.submission(p.submissionId)} className="inline-flex items-center gap-1 text-sm font-medium text-brand hover:underline">
          Open submission <ExternalLink className="size-3.5" aria-hidden />
        </Link>
      </header>

      <ScoreSummary d={d} />

      <section aria-labelledby="assignments-h" className="space-y-3">
        <h3 id="assignments-h" className="text-xl font-semibold">
          Reviewers
        </h3>
        {d.assignments.length === 0 ? (
          <EmptyState icon={<Users />} title="No reviewers assigned">
            Add a reviewer below.
          </EmptyState>
        ) : (
          <ul className="space-y-4">
            {d.assignments.map((a) => (
              <li key={a.chip.assignmentId}>
                <AssignmentCard a={a} tz={d.timezone} onToast={toast.show} />
              </li>
            ))}
          </ul>
        )}
        <AddReviewer submissionId={p.submissionId} number={p.number} topicIds={p.topics.map((t) => t.id)} onToast={toast.show} />
      </section>

      <ConflictsSection d={d} onToast={toast.show} />
      <Discussion submissionId={p.submissionId} />
      {toast.node}
    </div>
  );
}

function BackLink({ slug }: { slug: string }) {
  return (
    <Link to={reviewPaths.overview(slug)} className="inline-flex items-center gap-1 text-sm text-muted hover:text-ink">
      <ArrowLeft className="size-4" aria-hidden /> All reviews
    </Link>
  );
}

function ScoreSummary({ d }: { d: RevChairPaper }) {
  const s = d.summary;
  const target = Math.max(d.assignments.filter((a) => a.chip.status !== "declined").length, 1);
  const hot = (s.scoreSpread ?? 0) >= CONTROVERSIAL_SPREAD;
  return (
    <Card>
      <CardBody className="grid grid-cols-2 gap-4 sm:grid-cols-4">
        <div className="col-span-2 sm:col-span-1">
          <p className="text-xs font-medium uppercase tracking-wide text-muted">Progress</p>
          <Progress done={s.submittedCount} target={target} className="mt-1" />
        </div>
        <Metric label="Average">{formatScore(s.averageScore)}</Metric>
        <Metric label="Weighted">{formatScore(s.weightedScore)}</Metric>
        <Metric label="Spread">
          <span className={cn(hot && "text-danger")}>{s.scoreSpread ?? "—"}</span>
          {hot && (
            <span className="ml-2 inline-flex items-center gap-1 rounded-full bg-danger-soft px-2 py-0.5 align-middle text-xs font-medium text-danger">
              <AlertTriangle className="size-3" aria-hidden /> Controversial
            </span>
          )}
        </Metric>
      </CardBody>
    </Card>
  );
}

function Metric({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div>
      <p className="text-xs font-medium uppercase tracking-wide text-muted">{label}</p>
      <p className="mt-1 text-xl font-semibold tabular-nums">{children}</p>
    </div>
  );
}

const statusTone: Record<ReturnType<typeof chipTone>, BadgeTone> = {
  pending: "neutral",
  accepted: "brand",
  completed: "success",
  declined: "neutral",
  overdue: "danger",
};

function StatusBadge({ chip }: { chip: RevReviewerChip }) {
  const tone = chipTone(chip);
  const label = tone === "overdue" ? "Overdue" : tone === "completed" ? "Review submitted" : ASSIGNMENT_STATUS_LABELS[chip.status];
  return (
    <Badge tone={statusTone[tone]} className={cn(tone === "declined" && "line-through")}>
      {label}
    </Badge>
  );
}

function AssignmentCard({ a, tz, onToast }: { a: Assignment; tz: string; onToast: (m: string, k?: "success" | "error") => void }) {
  const slug = useManagedSlug();
  const c = a.chip;
  const remind = useRemind(slug);
  const unassign = useUnassign(slug);
  const [confirm, setConfirm] = useState<null | "normal" | "force">(null);
  const [removeError, setRemoveError] = useState<string | null>(null);

  const doRemove = (force: boolean) => {
    setRemoveError(null);
    unassign.mutate(
      { assignmentId: c.assignmentId, force },
      {
        onSuccess: () => {
          setConfirm(null);
          onToast(force ? `${c.name} was removed and the review deleted.` : `${c.name} was removed from this paper.`);
        },
        onError: (e) => {
          if (!force && isReviewSubmittedError(e)) setConfirm("force");
          else setRemoveError(errorText(e));
        },
      },
    );
  };

  return (
    <Card>
      <CardBody className="space-y-4">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0">
            <p className="break-words font-semibold">{c.name}</p>
            <div className="mt-1 flex flex-wrap items-center gap-2 text-sm">
              <StatusBadge chip={c} />
              {a.review?.aiDraftUsed && <AiBadge />}
              <span className="text-muted">
                {c.reminderCount ? `${c.reminderCount} ${c.reminderCount === 1 ? "reminder" : "reminders"} sent` : "No reminders sent"}
              </span>
            </div>
          </div>
          <div className="flex flex-wrap gap-2">
            {canRemind(c) && (
              <Button
                variant="secondary"
                className="h-9 px-3"
                loading={remind.isPending}
                onClick={() =>
                  remind.mutate(c.assignmentId, {
                    onSuccess: () => onToast(`Reminder sent to ${c.name}.`),
                    onError: (e) => onToast(`Could not send the reminder: ${errorText(e)}`, "error"),
                  })
                }
              >
                <Bell className="size-4" aria-hidden /> Remind
              </Button>
            )}
            <Button variant="secondary" className="h-9 px-3 text-danger" onClick={() => setConfirm("normal")}>
              <UserMinus className="size-4" aria-hidden /> Remove
            </Button>
          </div>
        </div>

        {c.status === "declined" && (
          <div className="rounded-md border border-line bg-paper px-3 py-2 text-sm">
            <span className="font-medium">Declined.</span> {a.declineReason ? <span className="text-muted">Reason: {a.declineReason}</span> : <span className="text-muted">No reason given.</span>}
          </div>
        )}

        {c.status !== "declined" && <DueEditor key={c.dueAt ?? "default"} chip={c} tz={tz} onToast={onToast} />}

        {a.review ? <ReviewBody review={a.review} tz={tz} /> : c.status !== "declined" && <p className="text-sm text-muted">No review saved yet.</p>}
      </CardBody>

      <ConfirmDialog
        open={confirm !== null}
        onClose={() => {
          setConfirm(null);
          setRemoveError(null);
        }}
        onConfirm={() => doRemove(confirm === "force")}
        title={confirm === "force" ? "Remove reviewer and delete the review?" : `Remove ${c.name}?`}
        confirmLabel={confirm === "force" ? "Remove anyway (deletes the review)" : "Remove reviewer"}
        danger
        loading={unassign.isPending}
      >
        {confirm === "force" ? (
          <p>
            {c.name} has already submitted a review for this paper. Removing the assignment permanently deletes that review and its scores. This cannot be undone.
          </p>
        ) : (
          <p>The assignment is removed and {c.name} will no longer see this paper as assigned.</p>
        )}
        {removeError && <Alert kind="error">{removeError}</Alert>}
      </ConfirmDialog>
    </Card>
  );
}

function AiBadge() {
  return (
    <Badge tone="accent">
      <Sparkles className="mr-1 size-3" aria-hidden /> AI-assisted
    </Badge>
  );
}

function DueEditor({ chip, tz, onToast }: { chip: RevReviewerChip; tz: string; onToast: (m: string, k?: "success" | "error") => void }) {
  const slug = useManagedSlug();
  const initial = isoToLocalInput(chip.dueAt, tz);
  const [value, setValue] = useState(initial);
  const [error, setError] = useState<string | null>(null);
  const update = useUpdateDue(slug);
  const dirty = value !== initial;
  return (
    <form
      className="flex flex-wrap items-end gap-2"
      onSubmit={(e) => {
        e.preventDefault();
        setError(null);
        update.mutate(
          { assignmentId: chip.assignmentId, dueAt: localInputToIso(value, tz) },
          { onSuccess: () => onToast(`Due date for ${chip.name} updated.`), onError: (err) => setError(errorText(err)) },
        );
      }}
    >
      <Field
        label="Due"
        type="datetime-local"
        value={value}
        onChange={(e) => setValue(e.target.value)}
        hint={chip.dueAt ? `${formatInstant(chip.dueAt, tz)} (${tz})` : `Uses the conference review deadline (${tz})`}
        error={error ?? undefined}
        className="w-full sm:w-64"
      />
      <div className="flex gap-2 pb-6">
        <Button type="submit" variant="secondary" className="h-10" disabled={!dirty} loading={update.isPending}>
          Save due date
        </Button>
        {dirty && (
          <Button type="button" variant="ghost" onClick={() => setValue(initial)}>
            Reset
          </Button>
        )}
      </div>
    </form>
  );
}

function ReviewBody({ review, tz }: { review: RevReview; tz: string }) {
  const sections: [string, string][] = [
    ["Summary", review.summary],
    ["Strengths", review.strengths],
    ["Weaknesses", review.weaknesses],
    ["Comments to authors", review.commentsToAuthors],
  ];
  return (
    <div className="space-y-4 border-t border-line pt-4">
      <p className="text-sm text-muted">
        {review.status === "submitted" ? (
          <>Submitted {formatInstant(review.submittedAt ?? review.updatedAt, tz)}</>
        ) : (
          <>
            <span className="font-medium text-ink">Draft</span> (not submitted) · last saved {formatInstant(review.updatedAt, tz)}
          </>
        )}
      </p>
      <dl className="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-3">
        {CRITERIA.map(({ key, label, labels }) => {
          const v = review[key] as number | null | undefined;
          return (
            <div key={key} className="rounded-md border border-line px-3 py-2">
              <dt className="text-xs font-medium uppercase tracking-wide text-muted">{label}</dt>
              <dd className="mt-0.5 text-sm">
                {v === null || v === undefined ? (
                  <span className="text-muted">—</span>
                ) : (
                  <>
                    <span className="font-semibold tabular-nums">{key === "overallScore" ? signed(v) : v}</span> {labels[v] ?? ""}
                  </>
                )}
              </dd>
            </div>
          );
        })}
      </dl>
      {sections.map(([label, text]) =>
        text.trim() ? (
          <div key={label}>
            <h4 className="text-sm font-semibold">{label}</h4>
            <p className="mt-1 whitespace-pre-wrap break-words text-sm">{text}</p>
          </div>
        ) : null,
      )}
      {review.confidentialComments.trim() && (
        <div className="rounded-md border border-accent/30 bg-accent/5 px-3 py-2.5">
          <h4 className="flex items-center gap-1.5 text-sm font-semibold text-[#8a6320]">
            <Lock className="size-3.5" aria-hidden /> Confidential comments (committee only)
          </h4>
          <p className="mt-1 whitespace-pre-wrap break-words text-sm">{review.confidentialComments}</p>
        </div>
      )}
    </div>
  );
}

function AddReviewer({ submissionId, number, topicIds, onToast }: { submissionId: string; number: number; topicIds: string[]; onToast: (m: string, k?: "success" | "error") => void }) {
  const slug = useManagedSlug();
  const q = useQuery(assignmentDataQuery(slug));
  const assign = useAssign(slug);
  const [error, setError] = useState<string | null>(null);
  const idx = useMemo(() => (q.data ? buildIndex(q.data) : null), [q.data]);
  const paperTopics = q.data?.papers.find((p) => p.submissionId === submissionId)?.topicIds ?? topicIds;
  return (
    <Card>
      <CardBody className="space-y-3">
        <h4 className="font-semibold">Add reviewer</h4>
        {q.isPending ? (
          <p className="text-sm text-muted">Loading reviewers…</p>
        ) : q.isError || !idx ? (
          <QueryError error={q.error} />
        ) : idx.reviewers.size === 0 ? (
          <p className="text-sm text-muted">There are no PC members yet. Invite them on the committee page.</p>
        ) : (
          <>
            <AddReviewerControl
              key={q.dataUpdatedAt}
              idx={idx}
              paper={{ submissionId, number, topicIds: paperTopics }}
              busy={assign.isPending}
              onAdd={(reviewerId) => {
                setError(null);
                assign.mutate(
                  { submissionId, reviewerId },
                  {
                    onSuccess: () => onToast(`${idx.reviewers.get(reviewerId)?.name ?? "Reviewer"} assigned and notified by email.`),
                    onError: (e) => setError(errorText(e)),
                  },
                );
              }}
            />
            <p className="text-xs text-muted">The reviewer is emailed. The due date defaults to the conference review deadline.</p>
          </>
        )}
        {error && <Alert kind="error">{error}</Alert>}
      </CardBody>
    </Card>
  );
}

function ConflictsSection({ d, onToast }: { d: RevChairPaper; onToast: (m: string, k?: "success" | "error") => void }) {
  const slug = useManagedSlug();
  const submissionId = d.paper.submissionId;
  const setConflict = useSetConflict(slug);
  const data = useQuery(assignmentDataQuery(slug));
  const [userId, setUserId] = useState("");
  const [reason, setReason] = useState("");
  const [error, setError] = useState<string | null>(null);
  const conflicted = new Set(d.conflicts.map((c) => c.userId));
  const candidates = (data.data?.reviewers ?? []).filter((r) => !conflicted.has(r.userId)).sort((a, b) => a.name.localeCompare(b.name));
  const removingId = setConflict.isPending && setConflict.variables?.conflict === false ? setConflict.variables.userId : undefined;

  return (
    <section aria-labelledby="conflicts-h">
      <Card>
        <CardBody className="space-y-4">
          <div>
            <h3 id="conflicts-h" className="text-xl font-semibold">
              Conflicts of interest
            </h3>
            <p className="mt-1 text-sm text-muted">Conflicted PC members cannot be assigned and cannot see this paper's reviews or discussion.</p>
          </div>
          {d.conflicts.length === 0 ? (
            <p className="text-sm text-muted">No conflicts recorded.</p>
          ) : (
            <ul className="divide-y divide-line">
              {d.conflicts.map((c) => (
                <li key={c.userId} className="flex flex-wrap items-center justify-between gap-2 py-2.5">
                  <div className="min-w-0">
                    <p className="flex items-center gap-1.5 font-medium">
                      <ShieldAlert className="size-4 text-accent" aria-hidden /> {c.name}
                    </p>
                    <p className="text-sm text-muted">
                      {CONFLICT_SOURCE_LABELS[c.source] ?? c.source}
                      {c.reason && ` · ${c.reason}`}
                    </p>
                  </div>
                  <Button
                    variant="ghost"
                    className="h-9 px-3"
                    loading={removingId === c.userId}
                    onClick={() => {
                      setError(null);
                      setConflict.mutate(
                        { submissionId, userId: c.userId, conflict: false, reason: "" },
                        { onSuccess: () => onToast(`Conflict for ${c.name} removed.`), onError: (e) => setError(errorText(e)) },
                      );
                    }}
                  >
                    <Trash2 className="size-4" aria-hidden /> Remove
                  </Button>
                </li>
              ))}
            </ul>
          )}
          <form
            className="grid gap-3 border-t border-line pt-4 md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] md:items-end"
            onSubmit={(e) => {
              e.preventDefault();
              if (!userId) return;
              setError(null);
              const name = candidates.find((r) => r.userId === userId)?.name ?? "the reviewer";
              setConflict.mutate(
                { submissionId, userId, conflict: true, reason: reason.trim() },
                {
                  onSuccess: () => {
                    setUserId("");
                    setReason("");
                    onToast(`Conflict recorded for ${name}.`);
                  },
                  onError: (err) =>
                    setError(isReviewSubmittedError(err) ? `${name} has already submitted a review for this paper. Remove the assignment first.` : errorText(err)),
                },
              );
            }}
          >
            <SelectField label="Add conflict" value={userId} onChange={(e) => setUserId(e.target.value)} disabled={data.isPending}>
              <option value="">{data.isPending ? "Loading…" : "Choose a PC member…"}</option>
              {candidates.map((r) => (
                <option key={r.userId} value={r.userId}>
                  {r.name}
                  {r.affiliation ? ` (${r.affiliation})` : ""}
                </option>
              ))}
            </SelectField>
            <Field label="Reason" value={reason} onChange={(e) => setReason(e.target.value)} placeholder="e.g. same institution" maxLength={300} />
            <Button type="submit" variant="secondary" disabled={!userId} loading={setConflict.isPending && setConflict.variables?.conflict === true}>
              Add conflict
            </Button>
          </form>
          <p className="text-xs text-muted">Adding a conflict removes the member's assignment to this paper if no review was submitted.</p>
          {error && <Alert kind="error">{error}</Alert>}
        </CardBody>
      </Card>
    </section>
  );
}

function Discussion({ submissionId }: { submissionId: string }) {
  const slug = useManagedSlug();
  const q = useQuery(discussionQuery(slug, submissionId));
  const post = usePostComment(slug, submissionId);
  const [body, setBody] = useState("");
  return (
    <section aria-labelledby="discussion-h">
      <Card>
        <CardBody className="space-y-4">
          <div>
            <h3 id="discussion-h" className="flex items-center gap-2 text-xl font-semibold">
              <MessageSquare className="size-5 text-muted" aria-hidden /> Discussion
            </h3>
            <p className="mt-1 text-sm text-muted">Visible to chairs and to reviewers of this paper who have submitted their review. Authors never see it.</p>
          </div>
          {q.isPending ? (
            <p className="text-sm text-muted">Loading…</p>
          ) : q.isError ? (
            <QueryError error={q.error} />
          ) : q.data.length === 0 ? (
            <p className="text-sm text-muted">No comments yet.</p>
          ) : (
            <ol className="space-y-3">
              {q.data.map((c) => (
                <li key={c.id} className={cn("rounded-lg border px-3.5 py-2.5", c.isMine ? "border-brand/20 bg-brand-soft/50" : "border-line")}>
                  <p className="flex flex-wrap items-baseline justify-between gap-2 text-sm">
                    <span className="font-medium">
                      {c.authorLabel}
                      {c.isMine && <span className="ml-1 font-normal text-muted">(you)</span>}
                    </span>
                    <time dateTime={c.createdAt} className="text-xs text-muted">
                      {formatTimestamp(c.createdAt)}
                    </time>
                  </p>
                  <p className="mt-1 whitespace-pre-wrap break-words text-sm">{c.body}</p>
                </li>
              ))}
            </ol>
          )}
          <form
            className="space-y-2"
            onSubmit={(e) => {
              e.preventDefault();
              const text = body.trim();
              if (!text) return;
              post.mutate(text, { onSuccess: () => setBody("") });
            }}
          >
            <TextareaField label="Add a comment" value={body} onChange={(e) => setBody(e.target.value)} rows={3} error={post.error ? errorText(post.error) : undefined} />
            <div className="flex justify-end">
              <Button type="submit" disabled={!body.trim()} loading={post.isPending}>
                Post comment
              </Button>
            </div>
          </form>
        </CardBody>
      </Card>
    </section>
  );
}

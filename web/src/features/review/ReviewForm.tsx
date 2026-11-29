import { createContext, useCallback, useContext, useEffect, useId, useMemo, useRef, useState, type ReactNode } from "react";
import { Controller, useForm, type UseFormReturn } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useQueryClient } from "@tanstack/react-query";
import { CheckCircle2, EyeOff, Loader2, Lock } from "lucide-react";
import { ApiError } from "@/lib/api";
import { applyServerErrors } from "@/lib/forms";
import { formatInstant } from "@/lib/dates";
import { cn } from "@/lib/cn";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { ConfirmDialog } from "@/components/ui/dialog";
import { TextareaField } from "@/components/ui/textarea";
import { revKeys, saveReview, type RevReview, type RevReviewInput, type RevWorkspace } from "./api";
import { CONFIDENCE_LABELS, CRITERIA, FIVE_VALUES, OVERALL_LABELS, OVERALL_VALUES, RATING_LABELS, formatOverall } from "./scores";
import { ReviewDisplay } from "./ReviewDisplay";

export const COMMENTS_MIN = 50;
const AUTOSAVE_MS = 30_000;

// ---------------------------------------------------------------------------
// Form values and schema

const score = (min: number, max: number) => z.number().int().min(min).max(max).nullable();

/** Validation depends on the intent: drafts only check ranges, submitting checks required fields. */
function makeSchema(intent: { current: "draft" | "submit" }) {
  return z
    .object({
      overallScore: score(-3, 3),
      confidence: score(1, 5),
      originality: score(1, 5),
      technicalQuality: score(1, 5),
      clarity: score(1, 5),
      relevance: score(1, 5),
      summary: z.string(),
      strengths: z.string(),
      weaknesses: z.string(),
      commentsToAuthors: z.string(),
      confidentialComments: z.string(),
      aiDraftUsed: z.boolean(),
    })
    .superRefine((v, ctx) => {
      if (intent.current !== "submit") return;
      if (v.overallScore == null) ctx.addIssue({ code: "custom", path: ["overallScore"], message: "Choose an overall evaluation." });
      if (v.confidence == null) ctx.addIssue({ code: "custom", path: ["confidence"], message: "Choose your confidence." });
      if (v.commentsToAuthors.trim().length < COMMENTS_MIN)
        ctx.addIssue({ code: "custom", path: ["commentsToAuthors"], message: `Write at least ${COMMENTS_MIN} characters of comments to the authors.` });
    });
}

export type ReviewFormValues = z.infer<ReturnType<typeof makeSchema>>;

const TEXT_KEYS = ["summary", "strengths", "weaknesses", "commentsToAuthors", "confidentialComments"] as const;
const SCORE_KEYS = ["overallScore", "confidence", "originality", "technicalQuality", "clarity", "relevance"] as const;

function reviewToValues(r: RevReview | null | undefined): ReviewFormValues {
  return {
    overallScore: r?.overallScore ?? null,
    confidence: r?.confidence ?? null,
    originality: r?.originality ?? null,
    technicalQuality: r?.technicalQuality ?? null,
    clarity: r?.clarity ?? null,
    relevance: r?.relevance ?? null,
    summary: r?.summary ?? "",
    strengths: r?.strengths ?? "",
    weaknesses: r?.weaknesses ?? "",
    commentsToAuthors: r?.commentsToAuthors ?? "",
    confidentialComments: r?.confidentialComments ?? "",
    aiDraftUsed: r?.aiDraftUsed ?? false,
  };
}

function valuesToInput(v: ReviewFormValues, submit: boolean): RevReviewInput {
  return {
    ...v,
    summary: v.summary.trim(),
    strengths: v.strengths.trim(),
    weaknesses: v.weaknesses.trim(),
    commentsToAuthors: v.commentsToAuthors.trim(),
    confidentialComments: v.confidentialComments.trim(),
    submit,
  };
}

// ---------------------------------------------------------------------------
// Prefill API (used by the AI assistant panel in the next phase)

export type ReviewDraftPatch = Partial<Omit<RevReviewInput, "submit">>;
export interface ApplyDraftOptions {
  /** Mark the review as started from the AI draft (default true). */
  markAiDraft?: boolean;
  /** Only fill text fields that are still empty and scores that are unset (default false: overwrite). */
  onlyEmpty?: boolean;
}

/**
 * Writes a partial review into a review form (marks the fields dirty so autosave picks them up).
 * Unknown/out-of-range scores are ignored.
 */
export function applyDraftToForm(form: UseFormReturn<ReviewFormValues>, partial: ReviewDraftPatch, opts: ApplyDraftOptions = {}) {
  const { markAiDraft = true, onlyEmpty = false } = opts;
  const current = form.getValues();
  const set = { shouldDirty: true, shouldValidate: form.formState.isSubmitted } as const;
  for (const k of TEXT_KEYS) {
    const v = partial[k];
    if (typeof v !== "string") continue;
    if (onlyEmpty && current[k].trim()) continue;
    form.setValue(k, v, set);
  }
  for (const k of SCORE_KEYS) {
    const v = partial[k];
    if (v === undefined) continue;
    const [min, max] = k === "overallScore" ? [-3, 3] : [1, 5];
    if (v !== null && (!Number.isInteger(v) || v < min || v > max)) continue;
    if (onlyEmpty && current[k] != null) continue;
    form.setValue(k, v, set);
  }
  if (markAiDraft || partial.aiDraftUsed) form.setValue("aiDraftUsed", true, set);
}

export interface ReviewFormApi {
  /** False when the review is read-only (closed, submitted elsewhere, no permission). */
  editable: boolean;
  applyDraftToForm: (partial: ReviewDraftPatch, opts?: ApplyDraftOptions) => void;
  getValues: () => ReviewFormValues;
}

type Bridge = { api: ReviewFormApi | null; setApi: (api: ReviewFormApi | null) => void };
const BridgeCtx = createContext<Bridge | null>(null);

/** Wrap the workspace so panels next to the form (e.g. the AI assistant) can prefill it. */
export function ReviewFormBridge({ children }: { children: ReactNode }) {
  const [api, setApi] = useState<ReviewFormApi | null>(null);
  const value = useMemo(() => ({ api, setApi }), [api]);
  return <BridgeCtx.Provider value={value}>{children}</BridgeCtx.Provider>;
}

/** The mounted review form's API, or null when no editable form is mounted. */
export function useReviewFormApi(): ReviewFormApi | null {
  return useContext(BridgeCtx)?.api ?? null;
}

// ---------------------------------------------------------------------------
// The form

type SaveState = { kind: "idle" } | { kind: "saving" } | { kind: "saved"; at: string } | { kind: "error"; message: string };

export function ReviewForm({ ws }: { ws: RevWorkspace }) {
  const [closed, setClosed] = useState(false);
  if (!ws.canEdit || closed || ws.assignment.status === "declined") {
    return <ReadOnlyReview ws={ws} closedNow={closed} />;
  }
  return <EditableReview ws={ws} onClosed={() => setClosed(true)} />;
}

function ReadOnlyReview({ ws, closedNow }: { ws: RevWorkspace; closedNow: boolean }) {
  return (
    <div className="space-y-4">
      <h2 className="text-xl font-semibold">Your review</h2>
      {ws.assignment.status === "declined" ? (
        <Alert kind="info">You declined this assignment.</Alert>
      ) : (
        <Alert kind="info">
          <span className="inline-flex items-center gap-1.5">
            <Lock className="size-4" aria-hidden />
            {closedNow ? "The review period has closed; your review can no longer be changed." : "This review can no longer be edited."}
          </span>
        </Alert>
      )}
      {ws.review ? (
        <Card className="p-4 sm:p-5">
          <ReviewDisplay review={ws.review} timeZone={ws.timezone} showConfidential />
        </Card>
      ) : (
        ws.assignment.status !== "declined" && <p className="text-sm text-muted">No review was written.</p>
      )}
    </div>
  );
}

function EditableReview({ ws, onClosed }: { ws: RevWorkspace; onClosed: () => void }) {
  const qc = useQueryClient();
  const assignmentId = ws.assignment.id;
  const intent = useRef<"draft" | "submit">("draft");
  const schema = useMemo(() => makeSchema(intent), []);
  const form = useForm<ReviewFormValues>({ resolver: zodResolver(schema), defaultValues: reviewToValues(ws.review) });
  const {
    control,
    register,
    handleSubmit,
    setError,
    reset,
    watch,
    getValues,
    formState: { errors, isDirty },
  } = form;

  const [status, setStatus] = useState<RevReview["status"] | null>(ws.review?.status ?? null);
  const submitted = status === "submitted";
  const [save, setSave] = useState<SaveState>(ws.review ? { kind: "saved", at: ws.review.updatedAt } : { kind: "idle" });
  const [topError, setTopError] = useState<string | null>(null);
  const [confirm, setConfirm] = useState<ReviewFormValues | null>(null);
  const [busy, setBusy] = useState<null | "draft" | "submit">(null);
  const [justSubmitted, setJustSubmitted] = useState(false);
  const saving = useRef(false);

  const doSave = useCallback(
    async (values: ReviewFormValues, submit: boolean, silent: boolean) => {
      if (saving.current) return false;
      saving.current = true;
      if (!silent) setBusy(submit ? "submit" : "draft");
      setSave({ kind: "saving" });
      setTopError(null);
      try {
        const saved = await saveReview(assignmentId, valuesToInput(values, submit));
        reset(values, { keepValues: true });
        setStatus(saved.status);
        setSave({ kind: "saved", at: saved.updatedAt });
        qc.setQueryData<RevWorkspace>(revKeys.workspace(assignmentId), (old) =>
          old
            ? {
                ...old,
                review: saved,
                assignment: {
                  ...old.assignment,
                  reviewStatus: saved.status,
                  status: old.assignment.status === "pending" ? (submit ? "completed" : "accepted") : old.assignment.status,
                },
              }
            : old,
        );
        qc.invalidateQueries({ queryKey: revKeys.home(ws.conferenceSlug) });
        qc.invalidateQueries({ queryKey: revKeys.mine });
        if (submit) {
          // Other reviews and the discussion may open up after submitting.
          qc.invalidateQueries({ queryKey: revKeys.workspace(assignmentId) });
          setJustSubmitted(true);
        }
        return true;
      } catch (e) {
        if (e instanceof ApiError && e.code === "review_closed") {
          onClosed();
          return false;
        }
        const general = applyServerErrors(e, setError);
        setSave({ kind: "error", message: silent ? "Autosave failed" : "Not saved" });
        if (!silent) setTopError(general ?? "Please correct the highlighted fields.");
        return false;
      } finally {
        saving.current = false;
        setBusy(null);
      }
    },
    [assignmentId, qc, reset, setError, onClosed, ws.conferenceSlug],
  );

  // Autosave drafts (never a submitted review: saving with submit=false would turn it back into a draft).
  const values = watch();
  const valuesKey = JSON.stringify(values);
  useEffect(() => {
    if (!isDirty || submitted) return;
    const t = window.setTimeout(() => {
      void doSave(getValues(), false, true);
    }, AUTOSAVE_MS);
    return () => window.clearTimeout(t);
    // Re-arming on every change debounces the autosave; it fires once typing pauses for 30s.
  }, [isDirty, submitted, valuesKey, doSave, getValues]);

  // Warn before leaving with unsaved changes.
  useEffect(() => {
    if (!isDirty) return;
    const onUnload = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = "";
    };
    window.addEventListener("beforeunload", onUnload);
    return () => window.removeEventListener("beforeunload", onUnload);
  }, [isDirty]);

  // Register the prefill API for panels next to the form.
  const bridge = useContext(BridgeCtx);
  const setApi = bridge?.setApi;
  useEffect(() => {
    if (!setApi) return;
    setApi({
      editable: true,
      applyDraftToForm: (partial, opts) => applyDraftToForm(form, partial, opts),
      getValues: () => form.getValues(),
    });
    return () => setApi(null);
  }, [setApi, form]);

  const onSaveDraft = () => {
    intent.current = "draft";
    void handleSubmit((v) => doSave(v, false, false))();
  };
  const onSubmit = () => {
    intent.current = "submit";
    void handleSubmit(
      (v) => {
        if (submitted) void doSave(v, true, false);
        else setConfirm(v);
      },
      () => setTopError("Please complete the required fields before submitting."),
    )();
  };

  const formId = useId();
  return (
    <form id={formId} noValidate onSubmit={(e) => e.preventDefault()} className="space-y-6" aria-label="Review form">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-xl font-semibold">Your review</h2>
        <SaveIndicator save={save} dirty={isDirty} submitted={submitted} />
      </div>

      {justSubmitted && (
        <Alert kind="success">
          Your review has been submitted. You can still revise it until the review deadline.
        </Alert>
      )}
      {submitted && !justSubmitted && (
        <Alert kind="info">This review has been submitted. Changes you make are saved with “Update review”.</Alert>
      )}
      {topError && <Alert kind="error">{topError}</Alert>}

      <input type="hidden" name="aiDraftUsed" value={String(values.aiDraftUsed)} readOnly />

      <Card className="space-y-6 p-4 sm:p-5">
        <Controller
          control={control}
          name="overallScore"
          render={({ field }) => (
            <ScaleField
              legend="Overall evaluation"
              required
              options={OVERALL_VALUES.map((v) => ({ value: v, short: formatOverall(v), label: OVERALL_LABELS[v] }))}
              value={field.value}
              onChange={field.onChange}
              error={errors.overallScore?.message}
              columns={7}
            />
          )}
        />
        <Controller
          control={control}
          name="confidence"
          render={({ field }) => (
            <ScaleField
              legend="Confidence"
              hint="How familiar are you with the topic of this paper?"
              required
              options={FIVE_VALUES.map((v) => ({ value: v, short: String(v), label: CONFIDENCE_LABELS[v] }))}
              value={field.value}
              onChange={field.onChange}
              error={errors.confidence?.message}
              columns={5}
            />
          )}
        />
      </Card>

      <Card className="space-y-6 p-4 sm:p-5">
        <div>
          <h3 className="font-semibold">Detailed scores</h3>
          <p className="text-sm text-muted">Optional. 1 = poor, 5 = excellent.</p>
        </div>
        {CRITERIA.map((c) => (
          <Controller
            key={c.key}
            control={control}
            name={c.key}
            render={({ field }) => (
              <ScaleField
                legend={c.label}
                options={FIVE_VALUES.map((v) => ({ value: v, short: String(v), label: RATING_LABELS[v] }))}
                value={field.value}
                onChange={field.onChange}
                error={errors[c.key]?.message}
                columns={5}
                clearable
              />
            )}
          />
        ))}
      </Card>

      <Card className="space-y-5 p-4 sm:p-5">
        <h3 className="font-semibold">Comments to the authors</h3>
        <TextareaField label="Summary of the paper" rows={4} hint={<Counter text={values.summary} />} error={errors.summary?.message} {...register("summary")} />
        <TextareaField label="Strengths" rows={4} hint={<Counter text={values.strengths} />} error={errors.strengths?.message} {...register("strengths")} />
        <TextareaField label="Weaknesses" rows={4} hint={<Counter text={values.weaknesses} />} error={errors.weaknesses?.message} {...register("weaknesses")} />
        <TextareaField
          label="Detailed comments to the authors"
          required
          rows={8}
          hint={<Counter text={values.commentsToAuthors} min={COMMENTS_MIN} />}
          error={errors.commentsToAuthors?.message}
          {...register("commentsToAuthors")}
        />
      </Card>

      <Card className="space-y-3 border-accent/40 bg-accent/5 p-4 sm:p-5">
        <p className="flex items-center gap-1.5 text-sm font-semibold text-[#8a6320]">
          <EyeOff className="size-4" aria-hidden /> Not shown to authors
        </p>
        <TextareaField
          label="Confidential comments to the program committee"
          rows={4}
          hint="Visible only to the chairs (and to other reviewers of this paper, if the conference allows it)."
          error={errors.confidentialComments?.message}
          {...register("confidentialComments")}
        />
      </Card>

      <div className="flex flex-col-reverse gap-2 border-t border-line pt-4 sm:flex-row sm:justify-end">
        {!submitted && (
          <Button type="button" variant="secondary" onClick={onSaveDraft} loading={busy === "draft"} disabled={busy !== null}>
            Save draft
          </Button>
        )}
        <Button type="button" onClick={onSubmit} loading={busy === "submit"} disabled={busy !== null}>
          {submitted ? "Update review" : "Submit review"}
        </Button>
      </div>

      <ConfirmDialog
        open={confirm !== null}
        onClose={() => setConfirm(null)}
        onConfirm={async () => {
          const v = confirm;
          if (!v) return;
          await doSave(v, true, false);
          setConfirm(null); // errors (if any) are shown above the form
        }}
        title="Submit your review?"
        confirmLabel="Submit review"
        loading={busy === "submit"}
      >
        <p>The chairs will see your review as complete. You can still revise it while the review phase is open.</p>
        {ws.canDiscuss === false && <p className="text-muted">After submitting you may be able to see other reviews and join the discussion of this paper.</p>}
      </ConfirmDialog>
    </form>
  );
}

function SaveIndicator({ save, dirty, submitted }: { save: SaveState; dirty: boolean; submitted: boolean }) {
  let content: ReactNode = null;
  if (save.kind === "saving")
    content = (
      <>
        <Loader2 className="size-3.5 animate-spin" aria-hidden /> Saving…
      </>
    );
  else if (save.kind === "error") content = <span className="text-danger">{save.message}</span>;
  else if (dirty) content = submitted ? "Unsaved changes" : "Unsaved changes · autosaves shortly";
  else if (save.kind === "saved")
    content = (
      <>
        <CheckCircle2 className="size-3.5 text-success" aria-hidden />
        {submitted ? "Saved" : "Draft saved"} {formatTime(save.at)}
      </>
    );
  return (
    <p className="inline-flex items-center gap-1.5 text-xs text-muted" aria-live="polite">
      {content}
    </p>
  );
}

function formatTime(iso: string) {
  const d = new Date(iso);
  const sameDay = d.toDateString() === new Date().toDateString();
  return sameDay ? d.toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit" }) : formatInstant(iso, Intl.DateTimeFormat().resolvedOptions().timeZone);
}

function Counter({ text, min }: { text: string; min?: number }) {
  const n = text.trim().length;
  if (min === undefined) return <span>{n} characters</span>;
  return (
    <span className={n >= min ? "text-success" : undefined}>
      {n} / {min} characters minimum{n >= min ? " ✓" : ""}
    </span>
  );
}

/** Accessible segmented radio scale. */
function ScaleField({
  legend,
  hint,
  required,
  options,
  value,
  onChange,
  error,
  columns,
  clearable,
}: {
  legend: string;
  hint?: string;
  required?: boolean;
  options: { value: number; short: string; label: string }[];
  value: number | null;
  onChange: (v: number | null) => void;
  error?: string;
  columns: 5 | 7;
  clearable?: boolean;
}) {
  const name = useId();
  return (
    <fieldset aria-describedby={error ? `${name}-err` : undefined}>
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <legend className="text-sm font-medium">
          {legend}
          {required && <span className="ml-0.5 text-danger">*</span>}
        </legend>
        {clearable && value != null && (
          <button type="button" onClick={() => onChange(null)} className="text-xs text-muted hover:text-ink">
            Clear
          </button>
        )}
      </div>
      {hint && <p className="mt-0.5 text-sm text-muted">{hint}</p>}
      <div className={cn("mt-2 grid gap-1.5", columns === 7 ? "grid-cols-1 sm:grid-cols-7" : "grid-cols-5")}>
        {options.map((o) => {
          const checked = value === o.value;
          return (
            <label
              key={o.value}
              className={cn(
                "relative flex cursor-pointer rounded-md border text-center transition-colors focus-within:outline-2 focus-within:outline-offset-2 focus-within:outline-brand",
                columns === 7 ? "items-center gap-3 px-3 py-2 sm:flex-col sm:gap-0.5 sm:px-1" : "flex-col items-center gap-0.5 px-1 py-2",
                checked ? "border-brand bg-brand text-white" : "border-line bg-surface hover:bg-paper",
                error && !checked && "border-danger/60",
              )}
            >
              <input
                type="radio"
                name={name}
                value={o.value}
                checked={checked}
                onChange={() => onChange(o.value)}
                className="sr-only"
                aria-label={`${o.short} ${o.label}`}
              />
              <span className={cn("font-semibold tabular-nums", columns === 7 ? "w-6 sm:w-auto" : "")}>{o.short}</span>
              <span className={cn("break-words leading-tight", columns === 7 ? "text-sm sm:text-[11px]" : "text-[11px] sm:text-xs", !checked && "text-muted")}>
                {o.label}
              </span>
            </label>
          );
        })}
      </div>
      {error && (
        <p id={`${name}-err`} className="mt-1.5 text-sm text-danger">
          {error}
        </p>
      )}
    </fieldset>
  );
}

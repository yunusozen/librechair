import { useEffect, useId, useState, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { CheckCircle2, ChevronDown, EyeOff, Info, Loader2, Sparkles } from "lucide-react";
import { formatInstant } from "@/lib/dates";
import { cn } from "@/lib/cn";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { ConfirmDialog } from "@/components/ui/dialog";
import { PlainText } from "@/features/conference/components";
import { workspaceQuery, type RevWorkspace } from "./api";
import { useReviewFormApi, type ReviewDraftPatch, type ReviewFormApi } from "./ReviewForm";
import { CONFIDENCE_LABELS, CRITERIA, RATING_LABELS, ScoreBadge } from "./scores";

type AiAssist = NonNullable<RevWorkspace["aiAnalysis"]>;
type AiDraft = NonNullable<AiAssist["draft"]>;

const POLL_MS = 10_000;
const POLL_MAX_MS = 10 * 60_000;

const TEXT_FIELDS = [
  { key: "summary", label: "Summary" },
  { key: "strengths", label: "Strengths" },
  { key: "weaknesses", label: "Weaknesses" },
  { key: "commentsToAuthors", label: "Comments to the authors" },
  { key: "confidentialComments", label: "Confidential comments (not shown to authors)" },
] as const;
type TextKey = (typeof TEXT_FIELDS)[number]["key"];

const SCORE_KEYS = ["overallScore", "confidence", "originality", "technicalQuality", "clarity", "relevance"] as const;

/**
 * AI assistant panel: AI-generated summary, key points and a suggested review that the reviewer can
 * copy into the review form. Rendered inside <ReviewFormBridge> next to <ReviewForm>.
 */
export function AiAssistSlot({ ws }: { ws: RevWorkspace }) {
  const ai = ws.aiAnalysis;
  if (!ai) return null;
  switch (ai.status) {
    case "pending":
    case "running":
      return <AnalysingCard assignmentId={ws.assignment.id} />;
    case "failed":
    case "skipped":
      return (
        <p className="flex items-center gap-1.5 text-sm text-muted">
          <Info className="size-4 shrink-0" aria-hidden /> The AI analysis is not available for this paper.
        </p>
      );
    case "done":
      return <AiPanel ai={ai} ws={ws} />;
    default:
      return null;
  }
}

// ---------------------------------------------------------------------------
// Pending / running: calm card + polling

function AnalysingCard({ assignmentId }: { assignmentId: string }) {
  const [startedAt] = useState(() => Date.now());
  // A second observer on the workspace query that only polls while the analysis is in progress.
  useQuery({
    ...workspaceQuery(assignmentId),
    refetchInterval: (query) => {
      const s = query.state.data?.aiAnalysis?.status;
      if (s !== "pending" && s !== "running") return false;
      return Date.now() - startedAt > POLL_MAX_MS ? false : POLL_MS;
    },
  });
  return (
    <Card className="p-4 sm:p-5">
      <div className="flex items-start gap-3" role="status">
        <Loader2 className="mt-0.5 size-5 shrink-0 animate-spin text-brand" aria-hidden />
        <div className="min-w-0">
          <p className="font-semibold">AI assistant — analysing the paper…</p>
          <p className="mt-1 text-sm text-muted">This can take a few minutes. The summary and a suggested review will appear here; you can start your review in the meantime.</p>
        </div>
      </div>
    </Card>
  );
}

// ---------------------------------------------------------------------------
// Done: summary, key points, suggested review, actions

function storageKey(assignmentId: string) {
  return `librechair:ai-assist:collapsed:${assignmentId}`;
}

function useStoredCollapsed(assignmentId: string): [boolean, (v: boolean) => void] {
  const [collapsed, setCollapsed] = useState<boolean>(() => {
    try {
      return window.localStorage.getItem(storageKey(assignmentId)) === "1";
    } catch {
      return false;
    }
  });
  const update = (v: boolean) => {
    setCollapsed(v);
    try {
      if (v) window.localStorage.setItem(storageKey(assignmentId), "1");
      else window.localStorage.removeItem(storageKey(assignmentId));
    } catch {
      // Storage unavailable (private mode, blocked): keep the in-memory state only.
    }
  };
  return [collapsed, update];
}

/** The draft as a form patch: non-empty texts and non-null scores only. */
function draftToPatch(d: AiDraft, only?: { texts?: readonly TextKey[]; scores?: boolean }): ReviewDraftPatch {
  const patch: ReviewDraftPatch = {};
  const texts = only ? (only.texts ?? []) : TEXT_FIELDS.map((f) => f.key);
  for (const k of texts) {
    const v = d[k];
    if (typeof v === "string" && v.trim()) patch[k] = v;
  }
  if (!only || only.scores) {
    for (const k of SCORE_KEYS) {
      const v = d[k];
      if (v != null) patch[k] = v;
    }
  }
  return patch;
}

/** True when applying the patch would overwrite something the reviewer already entered. */
function overwritesInput(api: ReviewFormApi, patch: ReviewDraftPatch): boolean {
  const cur = api.getValues();
  return (Object.keys(patch) as (keyof ReviewDraftPatch)[]).some((k) => {
    if (k === "aiDraftUsed") return false;
    const v = cur[k];
    return typeof v === "string" ? v.trim() !== "" && v !== patch[k] : v != null && v !== patch[k];
  });
}

type PendingReplace = { patch: ReviewDraftPatch; what: string };

function AiPanel({ ai, ws }: { ai: AiAssist; ws: RevWorkspace }) {
  const api = useReviewFormApi();
  const canApply = !!api?.editable;
  const draft = ai.draft ?? null;
  const [collapsed, setCollapsed] = useStoredCollapsed(ws.assignment.id);
  const [showDraft, setShowDraft] = useState(false);
  const [inserted, setInserted] = useState<string | null>(null);
  const [confirm, setConfirm] = useState<PendingReplace | null>(null);
  const bodyId = useId();
  const draftId = useId();

  // Clear the "inserted" note when the form goes away (e.g. after the review period closes).
  useEffect(() => {
    if (!canApply) setInserted(null);
  }, [canApply]);

  const apply = (patch: ReviewDraftPatch, onlyEmpty: boolean, what: string) => {
    if (!api) return;
    api.applyDraftToForm(patch, { markAiDraft: true, onlyEmpty });
    setInserted(what);
  };

  /** Per-section insert: confirm first if it would overwrite the reviewer's own input. */
  const insertSection = (patch: ReviewDraftPatch, what: string) => {
    if (!api || Object.keys(patch).length === 0) return;
    if (overwritesInput(api, patch)) setConfirm({ patch, what });
    else apply(patch, false, what);
  };

  const [lang, setLang] = useState<"en" | "tr">("en");
  const trans = lang === "tr" ? (ai.translation ?? null) : null;
  const tr = trans !== null;
  const summary = (trans ? trans.summary : ai.summary)?.trim() ?? "";
  const keyPoints = trans ? trans.keyPoints : ai.keyPoints;
  const hasOverview = summary !== "" || keyPoints.length > 0;

  return (
    <Card role="region" className="overflow-hidden" aria-labelledby={`${bodyId}-title`}>
      <div className="flex items-start justify-between gap-3 border-b border-line bg-brand-soft/50 px-4 py-3 sm:px-5">
        <div className="min-w-0">
          <h2 id={`${bodyId}-title`} className="flex items-center gap-2 text-lg font-semibold">
            <Sparkles className="size-5 shrink-0 text-brand" aria-hidden /> AI assistant
          </h2>
          <p className="mt-1 text-sm text-muted">
            Generated by AI from the submitted PDF. It can be wrong — read the paper and use your own judgement. You are responsible for the review you submit.
          </p>
        </div>
        {ai.translation && (
          <div role="group" aria-label="Language" className="inline-flex shrink-0 overflow-hidden rounded-md border border-line text-xs">
            {(["en", "tr"] as const).map((l) => (
              <button
                key={l}
                type="button"
                aria-pressed={lang === l}
                onClick={() => setLang(l)}
                className={cn("px-2.5 py-1.5 font-medium", lang === l ? "bg-brand text-white" : "bg-surface text-ink hover:bg-paper")}
              >
                {l === "en" ? "English" : "Türkçe"}
              </button>
            ))}
          </div>
        )}
        {hasOverview && (
          <Button
            type="button"
            variant="ghost"
            className="h-9 shrink-0 px-2.5"
            aria-expanded={!collapsed}
            aria-controls={bodyId}
            onClick={() => setCollapsed(!collapsed)}
          >
            <ChevronDown className={cn("size-4 transition-transform", collapsed && "-rotate-90")} aria-hidden />
            {collapsed ? "Show" : "Hide"}
            <span className="sr-only"> AI summary</span>
          </Button>
        )}
      </div>

      <div className="space-y-5 px-4 py-4 sm:px-5">
        {hasOverview && !collapsed && (
          <div id={bodyId} className="space-y-4 text-sm">
            {summary && (
              <div>
                <h3 className="mb-1 font-semibold">{tr ? "Özet" : "Summary"}</h3>
                <PlainText text={summary} className="leading-relaxed" />
              </div>
            )}
            {keyPoints.length > 0 && (
              <div>
                <h3 className="mb-1 font-semibold">{tr ? "Ana noktalar" : "Key points"}</h3>
                <ul className="list-disc space-y-1 pl-5 leading-relaxed">
                  {keyPoints.map((p, i) => (
                    <li key={i} className="break-words">
                      {p}
                    </li>
                  ))}
                </ul>
              </div>
            )}
          </div>
        )}

        {draft && (
          <div className="space-y-3 border-t border-line pt-4 first:border-t-0 first:pt-0">
            <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
              <h3 className="font-semibold">Suggested review</h3>
              <Button
                type="button"
                variant="secondary"
                className="h-9 self-start sm:self-auto"
                aria-expanded={showDraft}
                aria-controls={draftId}
                onClick={() => setShowDraft((v) => !v)}
              >
                <ChevronDown className={cn("size-4 transition-transform", !showDraft && "-rotate-90")} aria-hidden />
                {showDraft ? "Hide suggested review" : "Show suggested review"}
              </Button>
            </div>

            {showDraft && (
              <div id={draftId}>
                {tr && (
                  <p className="mb-2 text-xs text-muted">
                    Türkçe görünüm yalnızca okumak içindir; forma ekleme düğmeleri İngilizce metni ekler. / Turkish view is for reading only; the insert buttons add the English text.
                  </p>
                )}
                <DraftPreview
                  draft={draft}
                  texts={trans ? trans.draft : undefined}
                  onInsertScores={canApply ? () => insertSection(draftToPatch(draft, { scores: true }), "Suggested scores") : undefined}
                  onInsertText={canApply ? (k, label) => insertSection(draftToPatch(draft, { texts: [k] }), label) : undefined}
                />
              </div>
            )}

            {canApply ? (
              <div className="flex flex-col gap-2 sm:flex-row sm:flex-wrap">
                <Button type="button" variant="secondary" onClick={() => apply(draftToPatch(draft), true, "AI draft")}>
                  Fill empty fields
                </Button>
                <Button type="button" variant="ghost" onClick={() => setConfirm({ patch: draftToPatch(draft), what: "AI draft" })}>
                  Replace with AI draft
                </Button>
              </div>
            ) : (
              <p className="text-xs text-muted">The suggested review can be inserted while your review is editable.</p>
            )}

            {inserted && canApply && (
              <p role="status" className="flex items-start gap-1.5 rounded-md border border-accent/40 bg-accent/10 px-3 py-2 text-sm text-[#8a6320]">
                <CheckCircle2 className="mt-0.5 size-4 shrink-0" aria-hidden />
                <span>
                  {inserted === "AI draft" ? "AI draft inserted" : `${inserted} inserted from the AI draft`} — please edit before submitting.
                </span>
              </p>
            )}
          </div>
        )}

        {(ai.model || ai.generatedAt) && (
          <p className="border-t border-line pt-3 text-xs text-muted">
            {ai.model && <>Model: {ai.model}</>}
            {ai.model && ai.generatedAt && " · "}
            {ai.generatedAt && <>Generated {formatInstant(ai.generatedAt, ws.timezone)}</>}
          </p>
        )}
      </div>

      <ConfirmDialog
        open={confirm != null}
        onClose={() => setConfirm(null)}
        onConfirm={() => {
          if (confirm) apply(confirm.patch, false, confirm.what);
          setConfirm(null);
        }}
        title={confirm?.what === "AI draft" ? "Replace your review with the AI draft?" : `Replace with the AI suggestion?`}
        confirmLabel="Replace"
        danger
      >
        <p>
          {confirm?.what === "AI draft"
            ? "This overwrites the scores and texts you have already written with the AI-generated draft. Fields the AI left empty are kept."
            : `This overwrites what you have already entered for “${confirm?.what ?? ""}” with the AI suggestion.`}
        </p>
        <p className="text-muted">You can still edit everything afterwards, but your previous text will not be restored automatically.</p>
      </ConfirmDialog>
    </Card>
  );
}

function DraftPreview({
  draft,
  texts: shown,
  onInsertScores,
  onInsertText,
}: {
  draft: AiDraft;
  texts?: Pick<AiDraft, TextKey>;
  onInsertScores?: () => void;
  onInsertText?: (k: TextKey, label: string) => void;
}) {
  const criteria = CRITERIA.filter((c) => draft[c.key] != null);
  const hasScores = draft.overallScore != null || draft.confidence != null || criteria.length > 0;
  const src = shown ?? draft;
  const texts = TEXT_FIELDS.filter((f) => src[f.key]?.trim());
  return (
    <div className="space-y-4 rounded-md border border-line bg-paper/60 p-3 text-sm sm:p-4">
      {hasScores && (
        <PreviewBlock title="Suggested scores" onInsert={onInsertScores} insertLabel="Insert scores">
          <dl className="flex flex-wrap gap-x-6 gap-y-2">
            {draft.overallScore != null && (
              <div className="flex items-center gap-2">
                <dt className="text-muted">Overall</dt>
                <dd>
                  <ScoreBadge score={draft.overallScore} />
                </dd>
              </div>
            )}
            {draft.confidence != null && (
              <div className="flex items-center gap-2">
                <dt className="text-muted">Confidence</dt>
                <dd className="font-medium">
                  {draft.confidence} – {CONFIDENCE_LABELS[draft.confidence] ?? ""}
                </dd>
              </div>
            )}
            {criteria.map((c) => (
              <div key={c.key} className="flex items-center gap-2">
                <dt className="text-muted">{c.label}</dt>
                <dd className="font-medium">
                  {draft[c.key]} – {RATING_LABELS[draft[c.key] as number] ?? ""}
                </dd>
              </div>
            ))}
          </dl>
        </PreviewBlock>
      )}
      {texts.map((f) => (
        <PreviewBlock
          key={f.key}
          title={f.label}
          icon={f.key === "confidentialComments" ? <EyeOff className="size-4" aria-hidden /> : undefined}
          onInsert={onInsertText ? () => onInsertText(f.key, f.key === "confidentialComments" ? "Confidential comments" : f.label) : undefined}
          insertLabel={`Insert ${f.key === "confidentialComments" ? "confidential comments" : f.label.toLowerCase()}`}
        >
          <PlainText text={src[f.key]} className="leading-relaxed" />
        </PreviewBlock>
      ))}
      {!hasScores && texts.length === 0 && <p className="text-muted">The AI did not suggest any review content.</p>}
    </div>
  );
}

function PreviewBlock({
  title,
  icon,
  onInsert,
  insertLabel,
  children,
}: {
  title: string;
  icon?: ReactNode;
  onInsert?: () => void;
  insertLabel: string;
  children: ReactNode;
}) {
  return (
    <div>
      <div className="mb-1 flex items-center justify-between gap-2">
        <h4 className="flex items-center gap-1.5 font-semibold">
          {icon}
          {title}
        </h4>
        {onInsert && (
          <button
            type="button"
            onClick={onInsert}
            className="shrink-0 rounded-md px-2 py-1 text-xs font-medium text-brand hover:bg-brand-soft"
            aria-label={insertLabel}
          >
            Insert
          </button>
        )}
      </div>
      {children}
    </div>
  );
}

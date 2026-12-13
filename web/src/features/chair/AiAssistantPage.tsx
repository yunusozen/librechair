import { useMemo, useState, type ReactNode } from "react";
import { Link } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { AlertTriangle, ExternalLink, Eye, Loader2, RotateCw, ShieldCheck, Sparkles, Wand2 } from "lucide-react";
import { formatTimestamp } from "@/lib/dates";
import { cn } from "@/lib/cn";
import { Alert } from "@/components/ui/alert";
import { Badge, type BadgeTone } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Dialog } from "@/components/ui/dialog";
import { EmptyState } from "@/components/ui/empty-state";
import { SectionHeading } from "@/components/ui/page-header";
import { PageSpinner } from "@/components/ui/spinner";
import { QueryError } from "@/features/conference/components";
import { useManagedSlug } from "./ManageLayout";
import { reviewPaths } from "./review/api";
import { StatTile, useToast } from "./review/components";
import { CRITERIA, signed } from "./review/labels";
import {
  aiAnalysisQuery,
  aiErrorText,
  aiOverviewQuery,
  aiPaths,
  formatTokens,
  isActive,
  useAnalyzeAll,
  useRerun,
  warningTotal,
  type AiAnalysis,
  type AiDraft,
  type AiOverviewItem,
  type AiStatus,
  type AiWarnings,
} from "./ai/api";

const STATUS: Record<AiStatus, { label: string; tone: BadgeTone }> = {
  none: { label: "None", tone: "neutral" },
  pending: { label: "Queued", tone: "brand" },
  running: { label: "Running", tone: "brand" },
  done: { label: "Done", tone: "success" },
  failed: { label: "Failed", tone: "danger" },
  skipped: { label: "Skipped", tone: "neutral" },
};

function AiStatusBadge({ status }: { status: AiStatus }) {
  const s = STATUS[status];
  return (
    <Badge tone={s.tone} className="gap-1">
      {status === "running" && <Loader2 className="size-3 animate-spin" aria-hidden />}
      {s.label}
    </Badge>
  );
}

function WarningCount({ n }: { n: number }) {
  if (n <= 0) return <span className="text-muted tabular-nums">0</span>;
  return (
    <Badge tone="accent" className="gap-1 tabular-nums">
      <AlertTriangle className="size-3" aria-hidden />
      {n}
      <span className="sr-only">{n === 1 ? "warning" : "warnings"}</span>
    </Badge>
  );
}

function Tokens({ item }: { item: Pick<AiOverviewItem, "inputTokens" | "outputTokens"> }) {
  if (!item.inputTokens && !item.outputTokens) return <span className="text-muted">—</span>;
  return (
    <span className="whitespace-nowrap tabular-nums" title={`${item.inputTokens.toLocaleString()} input / ${item.outputTokens.toLocaleString()} output tokens`}>
      {formatTokens(item.inputTokens)} / {formatTokens(item.outputTokens)}
    </span>
  );
}

/** /conferences/$slug/manage/ai */
export function AiAssistantPage() {
  const slug = useManagedSlug();
  const q = useQuery(aiOverviewQuery(slug));
  const analyzeAll = useAnalyzeAll(slug);
  const rerun = useRerun(slug);
  const toast = useToast();
  const [viewing, setViewing] = useState<AiOverviewItem | null>(null);

  const stats = useMemo(() => {
    const c = { done: 0, active: 0, failed: 0, none: 0 };
    for (const i of q.data?.items ?? []) {
      if (i.status === "done") c.done++;
      else if (isActive(i.status)) c.active++;
      else if (i.status === "failed" || i.status === "skipped") c.failed++;
      else c.none++;
    }
    return c;
  }, [q.data]);

  if (q.isPending) return <PageSpinner />;
  if (q.isError) return <QueryError error={q.error} />;
  const o = q.data;
  const canRun = o.available && o.enabled;
  const items = [...o.items].sort((a, b) => a.number - b.number);

  const onAnalyzeAll = () =>
    analyzeAll.mutate(undefined, {
      onSuccess: (d) =>
        toast.show(d.queued === 0 ? "Nothing to queue: every paper already has an analysis." : `${d.queued} ${d.queued === 1 ? "analysis" : "analyses"} queued.`),
      onError: (e) => toast.show(aiErrorText(e), "error"),
    });

  const onRerun = (i: AiOverviewItem) =>
    rerun.mutate(i.submissionId, {
      onSuccess: () => toast.show(`Analysis of paper #${i.number} queued.`),
      onError: (e) => toast.show(`Could not re-run paper #${i.number}: ${aiErrorText(e)}`, "error"),
    });
  const rerunningId = rerun.isPending ? rerun.variables : undefined;

  const actions: RowActions = { onView: setViewing, onRerun, canRun, rerunningId };

  return (
    <div className="space-y-5">
      <SectionHeading
        title="AI assistant"
        description={
          <>
            Each uploaded paper version is analysed in the background: a summary, key points, a draft review for reviewers, and checks for chairs
            (anonymity, scope, format). Reviewers see only the summary and the draft review, never the chair-only checks.
            {o.available && o.model && (
              <>
                {" "}
                Model: <span className="font-medium text-ink">{o.model}</span>.
              </>
            )}
          </>
        }
      />

      {!o.available ? (
        <Alert kind="info">
          The server has no AI provider configured, so AI assistance is unavailable. A site administrator must set <code className="font-mono">ANTHROPIC_API_KEY</code> on
          the server to turn it on.
        </Alert>
      ) : !o.enabled ? (
        <Alert kind="info">
          AI assistance is switched off for this conference. Turn it on under{" "}
          <Link to={aiPaths.settings(slug)} className="font-medium underline">
            Settings
          </Link>{" "}
          (AI assistance) to start analysing papers.
        </Alert>
      ) : null}

      {o.available && (
        <>
          <dl className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5">
            <StatTile label="Analysed" value={stats.done} hint={items.length ? `of ${items.length}` : undefined} tone={items.length > 0 && stats.done === items.length ? "success" : undefined} />
            <StatTile label="In progress" value={stats.active} />
            <StatTile label="Failed / skipped" value={stats.failed} tone={stats.failed > 0 ? "danger" : undefined} />
            <StatTile label="Not analysed" value={stats.none} />
            <StatTile
              label="Tokens in / out"
              value={
                <span title={`${o.totalInputTokens.toLocaleString()} input / ${o.totalOutputTokens.toLocaleString()} output tokens`}>
                  {formatTokens(o.totalInputTokens)} / {formatTokens(o.totalOutputTokens)}
                </span>
              }
            />
          </dl>

          <div className="flex flex-wrap items-center justify-between gap-3">
            <p className="text-sm text-muted" aria-live="polite">
              {stats.active > 0 ? (
                <span className="inline-flex items-center gap-1.5">
                  <Loader2 className="size-3.5 animate-spin" aria-hidden /> {stats.active} in progress. This page refreshes automatically.
                </span>
              ) : (
                "Queues papers that have no analysis yet or whose analysis failed."
              )}
            </p>
            <Button onClick={onAnalyzeAll} loading={analyzeAll.isPending} disabled={!canRun}>
              {!analyzeAll.isPending && <Wand2 className="size-4" aria-hidden />}
              Analyse all missing
            </Button>
          </div>
        </>
      )}

      {items.length === 0 ? (
        o.available && (
          <EmptyState icon={<Sparkles />} title="No papers yet">
            Active submissions appear here once they are submitted.
          </EmptyState>
        )
      ) : (
        <>
          <DesktopTable items={items} {...actions} />
          <MobileCards items={items} {...actions} />
        </>
      )}

      <AnalysisDialog slug={slug} item={viewing} onClose={() => setViewing(null)} />
      {toast.node}
    </div>
  );
}

interface RowActions {
  onView: (i: AiOverviewItem) => void;
  onRerun: (i: AiOverviewItem) => void;
  canRun: boolean;
  rerunningId?: string;
}

function ActionButtons({ item, onView, onRerun, canRun, rerunningId }: RowActions & { item: AiOverviewItem }) {
  const busy = rerunningId === item.submissionId;
  return (
    <div className="flex flex-nowrap gap-1.5">
      <Button variant="secondary" className="h-8 whitespace-nowrap px-2.5" onClick={() => onView(item)} aria-label={`View analysis of paper ${item.number}`}>
        <Eye className="size-3.5" aria-hidden /> View
      </Button>
      {canRun && (
        <Button
          variant="ghost"
          className="h-8 whitespace-nowrap px-2.5"
          onClick={() => onRerun(item)}
          loading={busy}
          disabled={isActive(item.status)}
          aria-label={`Re-run analysis of paper ${item.number}`}
          title={isActive(item.status) ? "An analysis is already queued or running" : undefined}
        >
          {!busy && <RotateCw className="size-3.5" aria-hidden />} Re-run
        </Button>
      )}
    </div>
  );
}

function DesktopTable({ items, ...actions }: RowActions & { items: AiOverviewItem[] }) {
  return (
    <Card className="hidden overflow-x-auto xl:block">
      <table className="w-full text-left text-sm">
        <thead className="border-b border-line bg-paper/60 text-xs uppercase tracking-wide text-muted">
          <tr>
            <th scope="col" className="px-3 py-2.5 font-medium">#</th>
            <th scope="col" className="px-3 py-2.5 font-medium">Title</th>
            <th scope="col" className="px-3 py-2.5 font-medium">Status</th>
            <th scope="col" className="px-3 py-2.5 font-medium">Warnings</th>
            <th scope="col" className="px-3 py-2.5 font-medium">Tokens in / out</th>
            <th scope="col" className="px-3 py-2.5 font-medium">Completed</th>
            <th scope="col" className="px-3 py-2.5 font-medium"><span className="sr-only">Actions</span></th>
          </tr>
        </thead>
        <tbody className="divide-y divide-line">
          {items.map((i) => (
            <tr key={i.submissionId} className="align-top hover:bg-paper/60">
              <td className="px-3 py-3 font-medium tabular-nums text-muted">{i.number}</td>
              <td className="min-w-48 px-3 py-3">
                <span className="font-medium">{i.title}</span>
                {i.status === "failed" && i.error && <p className="mt-0.5 line-clamp-2 text-xs text-danger">{i.error}</p>}
              </td>
              <td className="px-3 py-3">
                <AiStatusBadge status={i.status} />
              </td>
              <td className="px-3 py-3">
                <WarningCount n={i.warningCount} />
              </td>
              <td className="px-3 py-3">
                <Tokens item={i} />
              </td>
              <td className="px-3 py-3 text-muted">{formatTimestamp(i.completedAt)}</td>
              <td className="whitespace-nowrap px-3 py-3">
                <ActionButtons item={i} {...actions} />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </Card>
  );
}

function MobileCards({ items, ...actions }: RowActions & { items: AiOverviewItem[] }) {
  return (
    <ul className="space-y-3 xl:hidden">
      {items.map((i) => (
        <li key={i.submissionId}>
          <Card className="p-4">
            <div className="flex items-start justify-between gap-3">
              <span className="text-sm font-medium tabular-nums text-muted">#{i.number}</span>
              <AiStatusBadge status={i.status} />
            </div>
            <p className="mt-0.5 break-words font-medium">{i.title}</p>
            {i.status === "failed" && i.error && <p className="mt-1 text-xs text-danger">{i.error}</p>}
            <div className="mt-3 grid grid-cols-2 gap-x-4 gap-y-2 text-sm sm:grid-cols-3">
              <div>
                <span className="block text-xs text-muted">Warnings</span>
                <WarningCount n={i.warningCount} />
              </div>
              <div>
                <span className="block text-xs text-muted">Tokens in / out</span>
                <Tokens item={i} />
              </div>
              <div>
                <span className="block text-xs text-muted">Completed</span>
                <span className="text-muted">{formatTimestamp(i.completedAt)}</span>
              </div>
            </div>
            <div className="mt-3">
              <ActionButtons item={i} {...actions} />
            </div>
          </Card>
        </li>
      ))}
    </ul>
  );
}

// ---------------------------------------------------------------------------
// Detail dialog

function AnalysisDialog({ slug, item, onClose }: { slug: string; item: AiOverviewItem | null; onClose: () => void }) {
  return (
    <Dialog
      open={item !== null}
      onClose={onClose}
      title={item ? `#${item.number} ${item.title}` : "Analysis"}
      className="max-w-3xl"
      footer={
        item && (
          <>
            <Link to={reviewPaths.submission(item.submissionId)} className="inline-flex items-center gap-1 text-sm font-medium text-brand hover:underline">
              Submission <ExternalLink className="size-3.5" aria-hidden />
            </Link>
            <Link to={reviewPaths.paper(slug, item.submissionId)} className="ml-4 inline-flex items-center gap-1 text-sm font-medium text-brand hover:underline">
              Reviews of this paper <ExternalLink className="size-3.5" aria-hidden />
            </Link>
          </>
        )
      }
    >
      {item && <AnalysisBody slug={slug} submissionId={item.submissionId} />}
    </Dialog>
  );
}

function AnalysisBody({ slug, submissionId }: { slug: string; submissionId: string }) {
  const q = useQuery(aiAnalysisQuery(slug, submissionId));
  if (q.isPending) return <div className="grid place-items-center py-10 text-muted" aria-label="Loading"><Loader2 className="size-6 animate-spin" /></div>;
  if (q.isError) return <QueryError error={q.error} />;
  const a = q.data;
  return (
    <div className="space-y-5 text-sm">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted">
        <AiStatusBadge status={a.status} />
        {a.paperVersion != null && <span>Paper version {a.paperVersion}</span>}
        {a.model && <span>Model {a.model}</span>}
        {(a.inputTokens > 0 || a.outputTokens > 0) && (
          <span>
            {formatTokens(a.inputTokens)} in / {formatTokens(a.outputTokens)} out tokens
          </span>
        )}
        {a.completedAt && <span>Completed {formatTimestamp(a.completedAt)}</span>}
      </div>

      {a.status === "failed" && <Alert kind="error">{a.error || "The analysis failed."}</Alert>}
      {a.status === "skipped" && <Alert kind="info">{a.error || "The analysis was skipped."}</Alert>}
      {isActive(a.status) && (
        <Alert kind="info">
          The analysis is {a.status === "pending" ? "queued" : "running"}. This view refreshes automatically.
        </Alert>
      )}
      {a.status === "none" && <Alert kind="info">This paper has not been analysed yet.</Alert>}

      {a.status === "done" && <Checks warnings={a.warnings} />}

      {a.summary && (
        <Block title="Summary">
          <Prose text={a.summary} />
        </Block>
      )}
      {a.keyPoints.length > 0 && (
        <Block title="Key points">
          <ul className="list-disc space-y-1 pl-5">
            {a.keyPoints.map((p, i) => (
              <li key={i}>{p}</li>
            ))}
          </ul>
        </Block>
      )}
      {a.draft && <Draft draft={a.draft} />}
      {a.status !== "done" && warningTotal(a.warnings) > 0 && <Checks warnings={a.warnings} />}
    </div>
  );
}

const CHECK_GROUPS: { key: keyof AiWarnings; label: string }[] = [
  { key: "anonymity", label: "Anonymity" },
  { key: "scope", label: "Scope" },
  { key: "format", label: "Format" },
];

function Checks({ warnings }: { warnings: AiAnalysis["warnings"] }) {
  const total = warningTotal(warnings);
  return (
    <section
      aria-labelledby="ai-checks-heading"
      className={cn("rounded-lg border px-4 py-3", total > 0 ? "border-accent/40 bg-accent/10" : "border-success/25 bg-success-soft")}
    >
      <h3 id="ai-checks-heading" className={cn("flex items-center gap-2 font-semibold", total > 0 ? "text-[#8a6320]" : "text-success")}>
        {total > 0 ? <AlertTriangle className="size-4" aria-hidden /> : <ShieldCheck className="size-4" aria-hidden />}
        Checks (chairs only)
      </h3>
      {total === 0 ? (
        <p className="mt-1 text-success">No issues found.</p>
      ) : (
        <div className="mt-2 space-y-3">
          {CHECK_GROUPS.filter((g) => warnings[g.key].length > 0).map((g) => (
            <div key={g.key}>
              <h4 className="text-xs font-semibold uppercase tracking-wide text-[#8a6320]">
                {g.label} ({warnings[g.key].length})
              </h4>
              <ul className="mt-1 list-disc space-y-1 pl-5 text-ink">
                {warnings[g.key].map((w, i) => (
                  <li key={i}>{w}</li>
                ))}
              </ul>
            </div>
          ))}
        </div>
      )}
      <p className="mt-2 text-xs text-muted">Reviewers never see these checks.</p>
    </section>
  );
}

function Draft({ draft }: { draft: AiDraft }) {
  const scores = CRITERIA.map((c) => ({ ...c, value: draft[c.key as keyof AiDraft] as number | null | undefined })).filter(
    (c) => c.value !== null && c.value !== undefined,
  );
  const texts: { label: string; text: string }[] = [
    { label: "Summary", text: draft.summary },
    { label: "Strengths", text: draft.strengths },
    { label: "Weaknesses", text: draft.weaknesses },
    { label: "Comments to authors", text: draft.commentsToAuthors },
    { label: "Confidential comments to the committee", text: draft.confidentialComments },
  ].filter((t) => t.text.trim() !== "");
  return (
    <Block title="Draft review (shown to reviewers)">
      {scores.length > 0 && (
        <dl className="mb-4 grid grid-cols-2 gap-2 sm:grid-cols-3">
          {scores.map((c) => (
            <div key={c.key} className="rounded-md border border-line bg-paper/60 px-3 py-2">
              <dt className="text-xs text-muted">Suggested {c.label.toLowerCase()}</dt>
              <dd className="font-medium">
                <span className="tabular-nums">{c.key === "overallScore" ? signed(c.value!) : c.value}</span> {c.labels[c.value!] ?? ""}
              </dd>
            </div>
          ))}
        </dl>
      )}
      <div className="space-y-3">
        {texts.map((t) => (
          <div key={t.label}>
            <h4 className="text-xs font-semibold uppercase tracking-wide text-muted">{t.label}</h4>
            <Prose text={t.text} className="mt-1" />
          </div>
        ))}
      </div>
    </Block>
  );
}

function Block({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section>
      <h3 className="mb-1.5 font-semibold">{title}</h3>
      {children}
    </section>
  );
}

function Prose({ text, className }: { text: string; className?: string }) {
  return <p className={cn("whitespace-pre-line break-words leading-relaxed", className)}>{text}</p>;
}

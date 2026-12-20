import { useEffect, useState } from "react";
import { Link } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { AlertTriangle, CheckCircle2, FileCheck2, Loader2, RotateCw, Trash2, Upload, Wand2, XCircle, HelpCircle } from "lucide-react";
import { Alert } from "@/components/ui/alert";
import { Badge, type BadgeTone } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Dialog } from "@/components/ui/dialog";
import { EmptyState } from "@/components/ui/empty-state";
import { SectionHeading } from "@/components/ui/page-header";
import { PageSpinner } from "@/components/ui/spinner";
import { TextareaField } from "@/components/ui/textarea";
import { QueryError } from "@/features/conference/components";
import { useManagedSlug } from "../ManageLayout";
import { reviewPaths } from "../review/api";
import { StatTile, useToast } from "../review/components";
import { isActive, type AiStatus } from "../ai/api";
import {
  formatCheckQuery,
  formatErrorText,
  formatOverviewQuery,
  formatRulesQuery,
  useCheckAll,
  useDeleteTemplate,
  useRerunCheck,
  useSaveRules,
  useUploadTemplate,
  type FormatOverviewItem,
} from "./api";

const VERDICT: Record<string, { label: string; tone: BadgeTone }> = {
  pass: { label: "Compliant", tone: "success" },
  fail: { label: "Problems", tone: "danger" },
  unsure: { label: "Needs a look", tone: "accent" },
};
const STATUS: Record<AiStatus, string> = { none: "Not checked", pending: "Queued", running: "Checking", done: "Done", failed: "Failed", skipped: "Skipped" };

function ResultBadge({ item }: { item: FormatOverviewItem }) {
  if (item.status === "done" && item.verdict) {
    const v = VERDICT[item.verdict];
    return <Badge tone={v.tone}>{v.label}</Badge>;
  }
  const tone: BadgeTone = item.status === "failed" ? "danger" : isActive(item.status) ? "brand" : "neutral";
  return (
    <Badge tone={tone} className="gap-1">
      {item.status === "running" && <Loader2 className="size-3 animate-spin" aria-hidden />}
      {STATUS[item.status]}
    </Badge>
  );
}

/** /conferences/$slug/manage/format-check */
export function FormatCheckPage() {
  const slug = useManagedSlug();
  const rulesQ = useQuery(formatRulesQuery(slug));
  const overviewQ = useQuery(formatOverviewQuery(slug));
  const save = useSaveRules(slug);
  const upload = useUploadTemplate(slug);
  const delTpl = useDeleteTemplate(slug);
  const checkAll = useCheckAll(slug);
  const rerun = useRerunCheck(slug);
  const toast = useToast();
  const [text, setText] = useState("");
  const [dirty, setDirty] = useState(false);
  const [viewing, setViewing] = useState<FormatOverviewItem | null>(null);
  const [showAll, setShowAll] = useState(false);

  useEffect(() => {
    if (rulesQ.data && !dirty) setText(rulesQ.data.rules);
  }, [rulesQ.data, dirty]);

  if (rulesQ.isPending || overviewQ.isPending) return <PageSpinner />;
  if (rulesQ.isError) return <QueryError error={rulesQ.error} />;
  if (overviewQ.isError) return <QueryError error={overviewQ.error} />;
  const rules = rulesQ.data;
  const o = overviewQ.data;
  // Once the chairs mark papers as presented, only those go into the proceedings: hide the rest by default.
  const presentedMode = o.items.some((i) => i.presented);
  const hiddenCount = presentedMode ? o.items.filter((i) => !i.presented).length : 0;
  const items = o.items.filter((i) => showAll || !presentedMode || i.presented).sort((a, b) => a.number - b.number);
  const canRun = o.available && o.enabled && o.hasRules;
  const counts = { pass: 0, fail: 0, unsure: 0, none: 0 };
  for (const i of items) {
    if (i.status === "done" && i.verdict) counts[i.verdict]++;
    else counts.none++;
  }

  return (
    <div className="space-y-5">
      <SectionHeading
        title="Camera-ready format check"
        description="The AI checks every uploaded camera-ready PDF against your format rules and the model paper (template), rule by rule. It is a first screening for organisers, not a final decision."
      />

      {!o.available ? (
        <Alert kind="info">
          The server has no AI provider configured. A site administrator must set <code className="font-mono">ANTHROPIC_API_KEY</code> on the server.
        </Alert>
      ) : !o.enabled ? (
        <Alert kind="info">
          AI assistance is switched off for this conference. Turn it on in <span className="font-medium">Settings</span> (AI assistance).
        </Alert>
      ) : null}

      <Card className="space-y-4 p-5">
        <h3 className="text-lg font-semibold">Rules and model paper</h3>
        <TextareaField
          label="Format rules"
          rows={14}
          value={text}
          onChange={(e) => {
            setText(e.target.value);
            setDirty(true);
          }}
          hint="Numbered rules in plain text, for example from your call for papers. Every rule is checked separately."
        />
        <div className="flex flex-wrap items-center gap-3">
          <Button
            loading={save.isPending}
            disabled={!dirty}
            onClick={() =>
              save.mutate(text, {
                onSuccess: () => {
                  setDirty(false);
                  toast.show("Rules saved.");
                },
                onError: (e) => toast.show(formatErrorText(e), "error"),
              })
            }
          >
            Save rules
          </Button>
          <label className="inline-flex cursor-pointer items-center gap-1.5 rounded-md border border-line bg-surface px-3 py-2 text-sm font-medium hover:bg-paper">
            <Upload className="size-4" aria-hidden /> {upload.isPending ? "Uploading…" : rules.hasTemplate ? "Replace model paper (PDF)" : "Upload model paper (PDF)"}
            <input
              type="file"
              accept="application/pdf"
              className="sr-only"
              onChange={(e) => {
                const f = e.target.files?.[0];
                e.target.value = "";
                if (f) upload.mutate(f, { onSuccess: () => toast.show("Model paper saved."), onError: (er) => toast.show(formatErrorText(er), "error") });
              }}
            />
          </label>
          {rules.hasTemplate && (
            <span className="inline-flex items-center gap-2 text-sm text-muted">
              <FileCheck2 className="size-4 text-success" aria-hidden /> {rules.templateName} ({Math.round(rules.templateSize / 1024)} KB)
              <Button variant="secondary" className="h-7 px-2" loading={delTpl.isPending} onClick={() => delTpl.mutate()} aria-label="Remove model paper">
                <Trash2 className="size-3.5" aria-hidden />
              </Button>
            </span>
          )}
        </div>
      </Card>

      <dl className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <StatTile label="Compliant" value={counts.pass} tone={counts.pass > 0 ? "success" : undefined} />
        <StatTile label="Problems" value={counts.fail} tone={counts.fail > 0 ? "danger" : undefined} />
        <StatTile label="Needs a look" value={counts.unsure} />
        <StatTile label="Not checked / running" value={counts.none} hint={items.length ? `of ${items.length}` : undefined} />
      </dl>

      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="space-y-1">
          <p className="text-sm text-muted">New camera-ready uploads are checked automatically once rules are saved. This queues the ones with no result or a failed one{presentedMode ? " (presented papers only)" : ""}.</p>
          {hiddenCount > 0 && (
            <label className="inline-flex cursor-pointer items-center gap-2 text-sm text-muted">
              <input type="checkbox" checked={showAll} onChange={(e) => setShowAll(e.target.checked)} />
              Also show {hiddenCount} paper{hiddenCount === 1 ? "" : "s"} not marked as presented
            </label>
          )}
        </div>
        <Button
          loading={checkAll.isPending}
          disabled={!canRun}
          onClick={() =>
            checkAll.mutate(undefined, {
              onSuccess: (d) => toast.show(d.queued === 0 ? "Nothing to queue." : `${d.queued} checks queued.`),
              onError: (e) => toast.show(formatErrorText(e), "error"),
            })
          }
        >
          {!checkAll.isPending && <Wand2 className="size-4" aria-hidden />} Check all missing
        </Button>
      </div>

      {items.length === 0 ? (
        <EmptyState icon={<FileCheck2 />} title="No camera-ready files yet">
          Papers appear here once authors upload their camera-ready version.
        </EmptyState>
      ) : (
        <Card className="overflow-x-auto">
          <table className="w-full text-left text-sm">
            <thead className="border-b border-line bg-paper/60 text-xs uppercase tracking-wide text-muted">
              <tr>
                <th className="px-3 py-2.5 font-medium">#</th>
                <th className="px-3 py-2.5 font-medium">Paper</th>
                <th className="px-3 py-2.5 font-medium">Result</th>
                <th className="px-3 py-2.5 font-medium">Fail / unsure / notes</th>
                <th className="px-3 py-2.5" />
              </tr>
            </thead>
            <tbody className="divide-y divide-line">
              {items.map((i) => (
                <tr key={i.submissionId} className="align-top hover:bg-paper/60">
                  <td className="px-3 py-3 font-medium tabular-nums text-muted">{i.number}</td>
                  <td className="max-w-sm px-3 py-3">
                    <Link to={reviewPaths.paper(slug, i.submissionId)} className="font-medium hover:text-brand hover:underline">
                      {i.title}
                    </Link>
                    {!i.presented && <p className="text-xs text-muted">Not marked as presented</p>}
                    {i.error && <p className="mt-0.5 text-xs text-danger">{i.error}</p>}
                  </td>
                  <td className="px-3 py-3">
                    <ResultBadge item={i} />
                  </td>
                  <td className="px-3 py-3 tabular-nums">{i.status === "done" ? `${i.failCount} / ${i.unsureCount} / ${i.warnCount}` : "—"}</td>
                  <td className="whitespace-nowrap px-3 py-3 text-right">
                    <Button variant="secondary" className="mr-2 h-8 px-3" disabled={i.status !== "done"} onClick={() => setViewing(i)}>
                      Details
                    </Button>
                    <Button
                      variant="secondary"
                      className="h-8 px-3"
                      disabled={!canRun || isActive(i.status) || rerun.isPending}
                      onClick={() =>
                        rerun.mutate(i.submissionId, {
                          onSuccess: () => toast.show(`Paper #${i.number} queued.`),
                          onError: (e) => toast.show(formatErrorText(e), "error"),
                        })
                      }
                      aria-label={`Check paper ${i.number} again`}
                    >
                      <RotateCw className="size-3.5" aria-hidden />
                    </Button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </Card>
      )}

      <CheckDialog slug={slug} item={viewing} onClose={() => setViewing(null)} />
      {toast.node}
    </div>
  );
}

function CheckDialog({ slug, item, onClose }: { slug: string; item: FormatOverviewItem | null; onClose: () => void }) {
  const q = useQuery({ ...formatCheckQuery(slug, item?.submissionId ?? ""), enabled: item !== null });
  const c = q.data;
  return (
    <Dialog open={item !== null} onClose={onClose} title={item ? `#${item.number} ${item.title}` : "Format check"} className="max-w-3xl">
      {q.isPending ? (
        <PageSpinner />
      ) : q.isError || !c ? (
        <Alert kind="error">The result could not be loaded.</Alert>
      ) : (
        <div className="space-y-4 text-sm">
          {c.summaryTr && <p className="rounded-lg bg-paper/60 p-3">{c.summaryTr}</p>}
          {c.summary && <p className="text-muted">{c.summary}</p>}
          <ul className="space-y-2">
            {c.checks.map((k, idx) => (
              <li key={idx} className="flex gap-2.5">
                {k.status === "pass" ? (
                  <CheckCircle2 className="mt-0.5 size-4 shrink-0 text-success" aria-label="Pass" />
                ) : k.status === "fail" ? (
                  <XCircle className="mt-0.5 size-4 shrink-0 text-danger" aria-label="Fail" />
                ) : k.status === "warn" ? (
                  <AlertTriangle className="mt-0.5 size-4 shrink-0 text-[#8a6320]" aria-label="Recommendation not followed" />
                ) : (
                  <HelpCircle className="mt-0.5 size-4 shrink-0 text-muted" aria-label="Unsure" />
                )}
                <div>
                  <p className="font-medium">{k.name}</p>
                  <p>{k.detailTr || k.detail}</p>
                  {k.detailTr && k.detail && <p className="text-xs text-muted">{k.detail}</p>}
                </div>
              </li>
            ))}
          </ul>
        </div>
      )}
    </Dialog>
  );
}

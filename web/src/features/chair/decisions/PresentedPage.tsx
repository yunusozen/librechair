import { useMemo, useState, type ReactNode } from "react";
import { Link } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { Award, CheckCircle2, FileText, Settings2 } from "lucide-react";
import { cn } from "@/lib/cn";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { ConfirmDialog } from "@/components/ui/dialog";
import { EmptyState } from "@/components/ui/empty-state";
import { SectionHeading } from "@/components/ui/page-header";
import { PageSpinner } from "@/components/ui/spinner";
import { QueryError } from "@/features/conference/components";
import { settingsQuery } from "@/features/conference/queries";
import { useManagedSlug } from "../ManageLayout";
import { errorText, reviewPaths } from "../review/api";
import { SearchBox, StatTile, useToast } from "../review/components";
import {
  type DocIssued,
  type DocIssueResult,
  type DocKind,
  type SubDecisionRow,
  countBySubmission,
  decisionsQuery,
  docErrorText,
  documentsQuery,
  isPdfUnavailable,
  managePaths,
  plural,
  shortDate,
  useIssueDocuments,
  useMarkPresented,
} from "./api";
import { RowCheck, SelectionBar, toggleIn } from "./components";

const EMPTY: DocIssued[] = [];

/** /conferences/$slug/manage/presented */
export function PresentedPage() {
  const slug = useManagedSlug();
  const dq = useQuery(decisionsQuery(slug));
  const sq = useQuery(settingsQuery(slug));
  const certQ = useQuery(documentsQuery(slug, "certificate"));
  const letterQ = useQuery(documentsQuery(slug, "acceptance_letter"));
  const mark = useMarkPresented(slug);
  const toast = useToast();

  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [search, setSearch] = useState("");

  const accepted = useMemo(() => (dq.data ?? []).filter((r) => r.status === "accepted").sort((a, b) => a.number - b.number), [dq.data]);
  const certs = useMemo(() => countBySubmission(certQ.data ?? EMPTY), [certQ.data]);
  const letters = useMemo(() => countBySubmission(letterQ.data ?? EMPTY), [letterQ.data]);

  const rows = useMemo(() => {
    const needle = search.trim().toLowerCase();
    const num = needle.replace(/^#/, "");
    if (!needle) return accepted;
    return accepted.filter((r) => r.title.toLowerCase().includes(needle) || String(r.number) === num || r.presenterNames.toLowerCase().includes(needle) || r.authorNames.toLowerCase().includes(needle));
  }, [accepted, search]);

  if (dq.isPending) return <PageSpinner />;
  if (dq.isError) return <QueryError error={dq.error} />;

  const tz = sq.data?.timezone ?? "UTC";
  const recipients = sq.data?.certificateRecipients;
  const presentedCount = accepted.filter((r) => r.presented).length;
  const withCert = accepted.filter((r) => certs.has(r.submissionId)).length;
  const readyRows = accepted.filter((r) => r.presented && r.hasCameraReady);
  // Selection only counts papers that are still accepted (a paper may have changed status meanwhile).
  const selectedRows = accepted.filter((r) => selected.has(r.submissionId));
  const selectedIds = selectedRows.map((r) => r.submissionId);
  const busyIds = new Set(mark.isPending ? (mark.variables?.submissionIds ?? []) : []);

  const setPresented = (ids: string[], presented: boolean, after?: () => void) => {
    if (ids.length === 0) return;
    mark.mutate(
      { submissionIds: ids, presented },
      {
        onSuccess: (res) => {
          toast.show(`${plural(res.updated, "paper")} marked as ${presented ? "presented" : "not presented"}.`);
          after?.();
        },
        onError: (e) => toast.show(`Could not update: ${errorText(e)}`, "error"),
      },
    );
  };

  const visibleIds = rows.map((r) => r.submissionId);
  const allVisibleSelected = visibleIds.length > 0 && visibleIds.every((id) => selected.has(id));
  const someVisibleSelected = visibleIds.some((id) => selected.has(id));
  const toggleAllVisible = (on: boolean) =>
    setSelected((s) => {
      const next = new Set(s);
      for (const id of visibleIds) {
        if (on) next.add(id);
        else next.delete(id);
      }
      return next;
    });
  const toggleRow = (id: string, on: boolean) => setSelected((s) => toggleIn(s, id, on));

  return (
    <div className="space-y-5">
      <SectionHeading
        title="Presented papers & certificates"
        description={
          <>
            After the conference, mark which accepted papers were actually presented. Then issue participation certificates for them. Certificates go to{" "}
            <span className="font-medium text-ink">{recipients === "all" ? "all authors" : recipients === "presenters" ? "the presenting authors" : "the recipients chosen in Settings"}</span>{" "}
            of each presented paper (
            <Link to={managePaths.settings(slug)} className="inline-flex items-center gap-0.5 font-medium text-brand hover:underline">
              <Settings2 className="size-3.5" aria-hidden /> change in Settings
            </Link>
            ).
          </>
        }
      />

      <dl className="grid grid-cols-2 gap-3 sm:grid-cols-3">
        <StatTile label="Accepted papers" value={accepted.length} />
        <StatTile label="Presented" value={presentedCount} hint={accepted.length ? `of ${accepted.length}` : undefined} tone={accepted.length > 0 && presentedCount === accepted.length ? "success" : undefined} />
        <StatTile label="With certificates" value={certQ.isPending ? "…" : withCert} hint={presentedCount ? `of ${presentedCount} presented` : undefined} />
      </dl>

      {(certQ.isError || letterQ.isError) && <Alert kind="error">Issued documents could not be loaded: {errorText(certQ.error ?? letterQ.error)}</Alert>}

      {accepted.length === 0 ? (
        <EmptyState
          icon={<Award />}
          title="No accepted papers yet"
          action={
            <Link to={managePaths.decisions(slug)} className="font-medium text-brand hover:underline">
              Go to decisions
            </Link>
          }
        >
          Accepted papers appear here once you record decisions.
        </EmptyState>
      ) : (
        <>
          <SearchBox value={search} onChange={setSearch} placeholder="Search by title, number or author" label="Search accepted papers" />

          <SelectionBar count={selectedIds.length} onClear={() => setSelected(new Set())}>
            <Button variant="secondary" className="h-8 px-3" disabled={mark.isPending} onClick={() => setPresented(selectedIds, true, () => setSelected(new Set()))}>
              Mark presented
            </Button>
            <Button variant="secondary" className="h-8 px-3" disabled={mark.isPending} onClick={() => setPresented(selectedIds, false, () => setSelected(new Set()))}>
              Mark not presented
            </Button>
          </SelectionBar>

          {rows.length === 0 ? (
            <p className="py-8 text-center text-sm text-muted">No papers match.</p>
          ) : (
            <PaperList
              rows={rows}
              slug={slug}
              tz={tz}
              certs={certs}
              letters={letters}
              docsLoading={certQ.isPending || letterQ.isPending}
              selected={selected}
              busyIds={busyIds}
              onToggle={toggleRow}
              onPresented={(r, v) => setPresented([r.submissionId], v)}
              allVisibleSelected={allVisibleSelected}
              someVisibleSelected={someVisibleSelected}
              onToggleAll={toggleAllVisible}
            />
          )}

          <div className="grid gap-4 lg:grid-cols-3">
            <IssueCard
              className="lg:col-span-2"
              kind="certificate"
              icon={<Award className="size-5" aria-hidden />}
              title="Participation certificates"
              description={
                <>
                  One certificate per recipient of each presented paper. Re-issuing revokes the recipient&rsquo;s previous certificate. Papers that are not marked as presented are
                  skipped.
                </>
              }
              selectedRows={selectedRows}
              allLabel={`Issue for all presented (${presentedCount})`}
              allDisabled={presentedCount === 0}
              readyRows={readyRows}
              onDone={(r) => toast.show(`${plural(r.issued, "certificate")} issued.`)}
            />
            <IssueCard
              kind="acceptance_letter"
              icon={<FileText className="size-5" aria-hidden />}
              title="Acceptance letters"
              description="Letters are sent automatically when you notify authors of an acceptance. Re-issue here if a letter needs to be regenerated (for example after a template change); the previous letter is revoked."
              selectedRows={selectedRows}
              onDone={(r) => toast.show(`${plural(r.issued, "acceptance letter")} issued.`)}
            />
          </div>
        </>
      )}
      {toast.node}
    </div>
  );
}

interface ListProps {
  rows: SubDecisionRow[];
  slug: string;
  tz: string;
  certs: Map<string, DocIssued[]>;
  letters: Map<string, DocIssued[]>;
  docsLoading: boolean;
  selected: Set<string>;
  busyIds: Set<string>;
  onToggle: (id: string, on: boolean) => void;
  onPresented: (r: SubDecisionRow, presented: boolean) => void;
  allVisibleSelected: boolean;
  someVisibleSelected: boolean;
  onToggleAll: (on: boolean) => void;
}

function DocStatus({ docs, loading, noun, tz }: { docs?: DocIssued[]; loading: boolean; noun: string; tz: string }) {
  if (loading) return <span className="text-xs text-muted">…</span>;
  if (!docs || docs.length === 0) return <span className="text-xs text-muted">None</span>;
  const latest = docs.reduce((a, b) => (a.issuedAt > b.issuedAt ? a : b));
  const emailed = docs.filter((d) => d.emailedAt).length;
  const names = docs.map((d) => d.recipientName).join(", ");
  return (
    <span className="inline-flex flex-col gap-0.5" title={names}>
      <Badge tone="success" className="w-fit gap-1">
        <CheckCircle2 className="size-3" aria-hidden /> {plural(docs.length, noun)}
      </Badge>
      <span className="text-xs text-muted">
        {shortDate(latest.issuedAt, tz)}
        {emailed > 0 ? `, ${emailed} emailed` : ", not emailed"}
      </span>
    </span>
  );
}

function CameraReadyFlag({ row }: { row: SubDecisionRow }) {
  if (row.hasCameraReady) return <span className="text-success">Uploaded</span>;
  return row.presented ? <span className="text-danger">Missing</span> : <span className="text-muted">—</span>;
}

function PresentedToggle({ row, busy, onPresented }: { row: SubDecisionRow; busy: boolean; onPresented: (r: SubDecisionRow, v: boolean) => void }) {
  return <Checkbox toggle label={row.presented ? "Presented" : "Not presented"} checked={row.presented} disabled={busy} onChange={(e) => onPresented(row, e.target.checked)} aria-label={`Paper ${row.number} presented`} />;
}

function PaperList({ rows, slug, tz, certs, letters, docsLoading, selected, busyIds, onToggle, onPresented, allVisibleSelected, someVisibleSelected, onToggleAll }: ListProps) {
  return (
    <>
      <Card className="hidden overflow-x-auto 2xl:block">
        <table className="w-full text-left text-sm">
          <thead className="border-b border-line bg-paper/60 text-xs uppercase tracking-wide text-muted">
            <tr>
              <th scope="col" className="w-10 px-3 py-2.5">
                <RowCheck checked={allVisibleSelected} indeterminate={someVisibleSelected} onChange={onToggleAll} label="Select all shown papers" />
              </th>
              <th scope="col" className="px-3 py-2.5 font-medium">#</th>
              <th scope="col" className="px-3 py-2.5 font-medium">Paper</th>
              <th scope="col" className="px-3 py-2.5 font-medium">Presenters</th>
              <th scope="col" className="px-3 py-2.5 font-medium">Presented</th>
              <th scope="col" className="px-3 py-2.5 font-medium">Camera-ready</th>
              <th scope="col" className="px-3 py-2.5 font-medium">Certificates</th>
              <th scope="col" className="px-3 py-2.5 font-medium">Acceptance letter</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-line">
            {rows.map((r) => {
              const sel = selected.has(r.submissionId);
              return (
                <tr key={r.submissionId} className={cn("align-top", sel ? "bg-brand-soft/50" : "hover:bg-paper/60")}>
                  <td className="px-3 py-3">
                    <RowCheck checked={sel} onChange={(on) => onToggle(r.submissionId, on)} label={`Select paper ${r.number}`} />
                  </td>
                  <td className="px-3 py-3 font-medium tabular-nums text-muted">{r.number}</td>
                  <td className="min-w-64 max-w-md px-3 py-3">
                    <Link to={reviewPaths.paper(slug, r.submissionId)} className="font-medium hover:text-brand hover:underline">
                      {r.title}
                    </Link>
                    {r.trackName && <p className="mt-0.5 text-xs text-muted">Track: {r.trackName}</p>}
                  </td>
                  <td className="max-w-xs px-3 py-3">{r.presenterNames || <span className="text-muted">Not specified</span>}</td>
                  <td className="whitespace-nowrap px-3 py-3">
                    <PresentedToggle row={r} busy={busyIds.has(r.submissionId)} onPresented={onPresented} />
                  </td>
                  <td className="whitespace-nowrap px-3 py-3">
                    <CameraReadyFlag row={r} />
                  </td>
                  <td className="px-3 py-3">
                    <DocStatus docs={certs.get(r.submissionId)} loading={docsLoading} noun="certificate" tz={tz} />
                  </td>
                  <td className="px-3 py-3">
                    <DocStatus docs={letters.get(r.submissionId)} loading={docsLoading} noun="letter" tz={tz} />
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </Card>

      <div className="space-y-3 2xl:hidden">
        <Checkbox label="Select all shown papers" checked={allVisibleSelected} onChange={(e) => onToggleAll(e.target.checked)} />
        <ul className="space-y-3">
          {rows.map((r) => {
            const sel = selected.has(r.submissionId);
            return (
              <li key={r.submissionId}>
                <Card className={cn("p-4", sel && "ring-2 ring-brand/30")}>
                  <div className="flex items-start gap-3">
                    <div className="pt-0.5">
                      <RowCheck checked={sel} onChange={(on) => onToggle(r.submissionId, on)} label={`Select paper ${r.number}`} />
                    </div>
                    <div className="min-w-0 flex-1">
                      <span className="text-sm font-medium tabular-nums text-muted">#{r.number}</span>
                      <Link to={reviewPaths.paper(slug, r.submissionId)} className="mt-0.5 block break-words font-medium hover:text-brand">
                        {r.title}
                      </Link>
                      <p className="mt-0.5 break-words text-xs text-muted">Presenters: {r.presenterNames || "not specified"}</p>
                    </div>
                  </div>
                  <div className="mt-3 grid grid-cols-1 gap-3 text-sm sm:grid-cols-2 lg:grid-cols-4">
                    <PresentedToggle row={r} busy={busyIds.has(r.submissionId)} onPresented={onPresented} />
                    <div>
                      <span className="block text-xs text-muted">Camera-ready</span>
                      <CameraReadyFlag row={r} />
                    </div>
                    <div>
                      <span className="block text-xs text-muted">Certificates</span>
                      <DocStatus docs={certs.get(r.submissionId)} loading={docsLoading} noun="certificate" tz={tz} />
                    </div>
                    <div>
                      <span className="block text-xs text-muted">Acceptance letter</span>
                      <DocStatus docs={letters.get(r.submissionId)} loading={docsLoading} noun="letter" tz={tz} />
                    </div>
                  </div>
                </Card>
              </li>
            );
          })}
        </ul>
      </div>
    </>
  );
}

/**
 * Issue card for certificates or acceptance letters. "Selected" always sends a non-empty id list; "all" (certificates only)
 * sends an empty list, which the server interprets as "all presented papers".
 */
function IssueCard({
  kind,
  icon,
  title,
  description,
  selectedRows,
  allLabel,
  allDisabled,
  readyRows,
  onDone,
  className,
}: {
  kind: DocKind;
  icon: ReactNode;
  title: string;
  description: ReactNode;
  selectedRows: SubDecisionRow[];
  allLabel?: string;
  allDisabled?: boolean;
  /** Presented papers with an uploaded camera-ready (certificates only). */
  readyRows?: SubDecisionRow[];
  onDone: (r: DocIssueResult) => void;
  className?: string;
}) {
  const slug = useManagedSlug();
  const issue = useIssueDocuments(slug, kind);
  const [sendEmail, setSendEmail] = useState(true);
  const [pending, setPending] = useState<"selected" | "all" | "ready" | null>(null);
  const [result, setResult] = useState<DocIssueResult | null>(null);
  const noun = kind === "certificate" ? "certificates" : "acceptance letters";
  const selectedCount = selectedRows.length;
  const selectedPresented = selectedRows.filter((r) => r.presented).length;

  const readyCount = readyRows?.length ?? 0;
  const run = (mode: "selected" | "all" | "ready") => {
    const ids = mode === "selected" ? selectedRows.map((r) => r.submissionId) : mode === "ready" ? (readyRows ?? []).map((r) => r.submissionId) : [];
    if (mode !== "all" && ids.length === 0) return; // never send [] by accident: it means "all"
    setResult(null);
    issue.mutate(
      { submissionIds: ids, sendEmail },
      {
        onSuccess: (r) => {
          setResult(r);
          setPending(null);
          onDone(r);
        },
        onError: () => setPending(null),
      },
    );
  };

  return (
    <Card className={cn("flex flex-col gap-4 p-5", className)}>
      <div className="flex items-start gap-3">
        <span className="grid size-9 shrink-0 place-items-center rounded-full bg-brand-soft text-brand">{icon}</span>
        <div>
          <h3 className="text-lg font-semibold">{title}</h3>
          <p className="mt-0.5 text-sm text-muted">{description}</p>
        </div>
      </div>
      <Checkbox
        label="Send by email"
        description={kind === "certificate" ? "Each recipient gets an email with the PDF and a verification link." : "The submitter and corresponding authors get the letter by email."}
        checked={sendEmail}
        onChange={(e) => setSendEmail(e.target.checked)}
      />
      <div className="flex flex-wrap gap-2">
        <Button variant={allLabel ? "secondary" : "primary"} disabled={selectedCount === 0 || issue.isPending} onClick={() => setPending("selected")}>
          {kind === "certificate" ? "Issue certificates for selected" : "Re-issue acceptance letters"}
          {selectedCount > 0 && ` (${selectedCount})`}
        </Button>
        {readyRows && (
          <Button disabled={readyCount === 0 || issue.isPending} onClick={() => setPending("ready")}>
            Issue for presented with camera-ready ({readyCount})
          </Button>
        )}
        {allLabel && (
          <Button variant={readyRows ? "secondary" : "primary"} disabled={allDisabled || issue.isPending} onClick={() => setPending("all")}>
            {allLabel}
          </Button>
        )}
      </div>
      {selectedCount === 0 && <p className="-mt-2 text-xs text-muted">Select papers in the list to issue for specific papers.</p>}

      {issue.isError && (
        <Alert kind="error">
          {isPdfUnavailable(issue.error) ? <strong className="font-medium">PDF rendering is not configured on the server. </strong> : null}
          {isPdfUnavailable(issue.error) ? "Documents cannot be generated until the site administrator sets it up." : docErrorText(issue.error)}
        </Alert>
      )}
      {result && <IssueResult result={result} noun={noun} sendEmail={sendEmail} />}

      <ConfirmDialog
        open={pending !== null}
        onClose={() => setPending(null)}
        title={`Issue ${noun}?`}
        confirmLabel={sendEmail ? "Issue and email" : "Issue"}
        loading={issue.isPending}
        onConfirm={() => pending && run(pending)}
      >
        <p>
          {pending === "all"
            ? `Certificates will be issued for all ${allLabel?.match(/\d+/)?.[0] ?? ""} presented papers, including those without a camera-ready.`
            : pending === "ready"
              ? `Certificates will be issued for the ${readyCount} presented papers that have a camera-ready uploaded.`
              : `${title} will be issued for ${plural(selectedCount, "selected paper")}.`}
          {kind === "certificate" && pending === "selected" && selectedPresented < selectedCount && ` ${selectedCount - selectedPresented} of them are not marked as presented and will be skipped.`}
        </p>
        <p>Any previously issued {noun} for the same recipients are revoked and replaced.</p>
        <p>{sendEmail ? "Recipients are emailed right away." : "No email is sent; recipients can still download them from their documents page."}</p>
      </ConfirmDialog>
    </Card>
  );
}

function IssueResult({ result, noun, sendEmail }: { result: DocIssueResult; noun: string; sendEmail: boolean }) {
  return (
    <div className="rounded-lg border border-line bg-paper/60 p-3 text-sm" role="status">
      <p>
        <span className="font-medium">{result.issued}</span> {result.issued === 1 ? noun.replace(/s$/, "") : noun} issued
        {sendEmail && (
          <>
            , <span className="font-medium">{result.emailed}</span> emailed
          </>
        )}
        {result.skipped.length > 0 && (
          <>
            , <span className="font-medium text-[#8a6320]">{result.skipped.length}</span> skipped
          </>
        )}
        .
      </p>
      {result.skipped.length > 0 && (
        <ul className="mt-2 max-h-40 space-y-1 overflow-y-auto text-xs">
          {result.skipped.map((s) => (
            <li key={s.submissionId} className="flex gap-2">
              <span className="tabular-nums text-muted">#{s.number}</span>
              <span>{s.reason}</span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

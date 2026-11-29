import { useState, type ReactNode } from "react";
import { Link } from "@tanstack/react-router";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Clock, Download, FileText, Pencil, ShieldCheck, Upload, UserCheck } from "lucide-react";
import { ApiError, call, client } from "@/lib/api";
import { formatInstant } from "@/lib/dates";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { ConfirmDialog, Dialog } from "@/components/ui/dialog";
import { buttonClass } from "@/components/ui/link-button";
import { SelectField } from "@/components/ui/select";
import { PageSpinner } from "@/components/ui/spinner";
import { PlainText, QueryError } from "@/features/conference/components";
import {
  fileDownloadUrl,
  subKeys,
  submissionQuery,
  uploadSubmissionFile,
  type SubDetail,
  type SubFile,
  type SubFileKind,
} from "./api";
import { DoubleBlindNotice, FILE_KIND_LABELS, FileDropzone, SubStatusBadge, formatBytes, useFlash } from "./components";
import { subPaths, useRouteParam } from "./nav";
import { AuthorReviewsSection, DecisionPanel, DocumentsSection } from "./OutcomeSections";

/** /submissions/$submissionId */
export function SubmissionDetailPage() {
  const id = useRouteParam("submissionId");
  const q = useQuery(submissionQuery(id));
  const [flash, dismiss] = useFlash(id);

  if (q.isPending) return <PageSpinner />;
  if (q.isError)
    return (
      <div className="mx-auto max-w-3xl">
        <QueryError error={q.error} notFound="This submission does not exist or you do not have access to it." />
      </div>
    );
  return <Detail d={q.data} flash={flash} onDismiss={dismiss} />;
}

function Detail({ d, flash, onDismiss }: { d: SubDetail; flash: string | null; onDismiss: () => void }) {
  const p = d.permissions;
  const canUpload = p.canUploadPaper || p.canUploadSupplementary || p.canUploadCameraReady;
  const [uploadOpen, setUploadOpen] = useState(false);
  const [withdrawOpen, setWithdrawOpen] = useState(false);

  return (
    <div className="mx-auto max-w-4xl space-y-6">
      {flash && (
        <div className="flex items-start gap-2">
          <Alert kind="success" className="flex-1">
            {flash}
          </Alert>
          <button type="button" onClick={onDismiss} className="mt-2 text-sm text-muted hover:text-ink" aria-label="Dismiss message">
            Dismiss
          </button>
        </div>
      )}

      <div className="space-y-3 border-b border-line pb-5">
        <div className="flex flex-wrap items-center gap-2 text-sm">
          <Link to="/conferences/$slug" params={{ slug: d.conferenceSlug }} className="font-serif font-semibold tracking-wide text-accent hover:underline">
            {d.conferenceAcronym}
          </Link>
          <span className="text-muted">·</span>
          <span className="font-medium text-muted">Submission #{d.number}</span>
          <SubStatusBadge status={d.status} />
          {d.viewerIsChair && !d.viewerIsAuthor && (
            <Badge tone="accent">
              <ShieldCheck className="mr-1 size-3" aria-hidden /> Chair view
            </Badge>
          )}
        </div>
        <h1 className="break-words text-2xl font-semibold sm:text-3xl">{d.title}</h1>
        <DeadlineInfo d={d} />
        {(p.canEdit || canUpload || p.canWithdraw) && (
          <div className="flex flex-wrap gap-2 pt-1">
            {p.canEdit && (
              <Link to={subPaths.edit(d.id)} className={buttonClass("primary")}>
                <Pencil className="size-4" aria-hidden /> Edit
              </Link>
            )}
            {canUpload && (
              <Button variant="secondary" onClick={() => setUploadOpen(true)}>
                <Upload className="size-4" aria-hidden /> Upload new version
              </Button>
            )}
            {p.canWithdraw && (
              <Button variant="ghost" className="text-danger hover:bg-danger-soft" onClick={() => setWithdrawOpen(true)}>
                Withdraw
              </Button>
            )}
          </div>
        )}
      </div>

      <DecisionPanel d={d} onUploadCameraReady={() => setUploadOpen(true)} />
      <DocumentsSection d={d} />

      <Section title="Abstract">
        <PlainText text={d.abstract} className="text-[15px] leading-relaxed" />
      </Section>

      <Section title="Classification">
        <dl className="grid gap-4 text-sm sm:grid-cols-[8rem_1fr]">
          <dt className="font-medium text-muted">Keywords</dt>
          <dd className="flex flex-wrap gap-1.5">
            {d.keywords.length ? d.keywords.map((k) => <Badge key={k} tone="brand">{k}</Badge>) : <span className="text-muted">—</span>}
          </dd>
          <dt className="font-medium text-muted">Track</dt>
          <dd>{d.track?.name ?? <span className="text-muted">—</span>}</dd>
          <dt className="font-medium text-muted">Topics</dt>
          <dd className="flex flex-wrap gap-1.5">
            {d.topics.length ? d.topics.map((t) => <Badge key={t.id}>{t.name}</Badge>) : <span className="text-muted">—</span>}
          </dd>
        </dl>
      </Section>

      <Section title="Authors">
        <AuthorsList d={d} />
      </Section>

      <Section title="Files">
        <FilesList d={d} />
      </Section>

      <AuthorReviewsSection d={d} />

      <p className="text-xs text-muted">
        Submitted {formatInstant(d.createdAt, d.timezone)} · last updated {formatInstant(d.updatedAt, d.timezone)}
      </p>

      {uploadOpen && <UploadDialog d={d} onClose={() => setUploadOpen(false)} />}
      <WithdrawDialog d={d} open={withdrawOpen} onClose={() => setWithdrawOpen(false)} />
    </div>
  );
}

function DeadlineInfo({ d }: { d: SubDetail }) {
  const lines: string[] = [];
  if (d.permissions.canEdit && d.submissionDeadline) lines.push(`You can edit until ${formatInstant(d.submissionDeadline, d.timezone)}.`);
  // The camera-ready deadline is shown in the decision panel for accepted papers.
  if (d.permissions.canUploadCameraReady && d.cameraReadyDeadline && d.status !== "accepted")
    lines.push(`Camera-ready version due ${formatInstant(d.cameraReadyDeadline, d.timezone)}.`);
  if (!lines.length) return null;
  return (
    <div className="space-y-1">
      {lines.map((l) => (
        <p key={l} className="flex items-start gap-1.5 text-sm text-muted">
          <Clock className="mt-0.5 size-4 shrink-0" aria-hidden />
          {l}
        </p>
      ))}
    </div>
  );
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section>
      <h2 className="mb-3 text-xl font-semibold">{title}</h2>
      {children}
    </section>
  );
}

function AuthorsList({ d }: { d: SubDetail }) {
  const authors = [...d.authors].sort((a, b) => a.position - b.position);
  return (
    <Card className="divide-y divide-line">
      {authors.map((a, i) => (
        <div key={a.id} className="flex flex-col gap-2 px-4 py-3 sm:flex-row sm:items-start sm:justify-between sm:px-5">
          <div className="flex min-w-0 gap-3">
            <span className="mt-0.5 grid size-6 shrink-0 place-items-center rounded-full bg-brand-soft text-xs font-semibold text-brand">{i + 1}</span>
            <div className="min-w-0">
              <p className="font-medium">
                {a.firstName} {a.lastName}
              </p>
              <p className="break-all text-sm text-muted">{a.email}</p>
              {(a.affiliation || a.country) && <p className="text-sm text-muted">{[a.affiliation, a.country].filter(Boolean).join(", ")}</p>}
            </div>
          </div>
          <div className="flex flex-wrap items-center gap-1.5 pl-9 sm:pl-0">
            {a.isCorresponding && <Badge tone="brand">Corresponding</Badge>}
            {a.isPresenter && <Badge tone="accent">Presenter</Badge>}
            {a.hasAccount ? (
              <span className="inline-flex items-center gap-1 text-xs text-success" title="A LibreChair account with this email exists">
                <UserCheck className="size-3.5" aria-hidden /> Has account
              </span>
            ) : (
              <span className="text-xs text-muted" title="No LibreChair account with this email yet">
                No account yet
              </span>
            )}
          </div>
        </div>
      ))}
    </Card>
  );
}

const KIND_ORDER: SubFileKind[] = ["paper", "supplementary", "camera_ready"];

function FilesList({ d }: { d: SubDetail }) {
  const groups = KIND_ORDER.map((kind) => ({
    kind,
    files: d.files.filter((f) => f.kind === kind).sort((a, b) => b.version - a.version),
  })).filter((g) => g.files.length);
  if (!groups.length) return <p className="text-sm text-muted">No files uploaded yet.</p>;
  return (
    <div className="space-y-4">
      {groups.map((g) => (
        <Card key={g.kind}>
          <div className="border-b border-line px-4 py-2.5 text-sm font-semibold sm:px-5">{FILE_KIND_LABELS[g.kind]}</div>
          <ul className="divide-y divide-line">
            {g.files.map((f, i) => (
              <FileRow key={f.id} d={d} f={f} latest={i === 0} />
            ))}
          </ul>
        </Card>
      ))}
    </div>
  );
}

function FileRow({ d, f, latest }: { d: SubDetail; f: SubFile; latest: boolean }) {
  return (
    <li className="flex items-center gap-3 px-4 py-3 sm:px-5">
      <FileText className={latest ? "size-5 shrink-0 text-brand" : "size-5 shrink-0 text-muted"} aria-hidden />
      <div className="min-w-0 flex-1">
        <p className="flex flex-wrap items-center gap-2 text-sm">
          <span className="font-medium">Version {f.version}</span>
          {latest && <Badge tone="success">Current</Badge>}
        </p>
        <p className="truncate text-xs text-muted">
          {f.originalName} · {formatBytes(f.sizeBytes)} · {formatInstant(f.uploadedAt, d.timezone)}
        </p>
      </div>
      <a
        href={fileDownloadUrl(d.id, f.id)}
        download
        className="inline-flex shrink-0 items-center gap-1 rounded-md px-2 py-1.5 text-sm font-medium text-brand hover:bg-brand-soft"
        aria-label={`Download ${FILE_KIND_LABELS[f.kind]} version ${f.version}`}
      >
        <Download className="size-4" aria-hidden />
        <span className="hidden sm:inline">Download</span>
      </a>
    </li>
  );
}

function UploadDialog({ d, onClose }: { d: SubDetail; onClose: () => void }) {
  const qc = useQueryClient();
  const p = d.permissions;
  const kinds = KIND_ORDER.filter((k) => (k === "paper" ? p.canUploadPaper : k === "supplementary" ? p.canUploadSupplementary : p.canUploadCameraReady));
  const [kind, setKind] = useState<SubFileKind>(kinds.includes("camera_ready") ? "camera_ready" : kinds[0]);
  const [file, setFile] = useState<File | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [progress, setProgress] = useState<number | null>(null);

  const maxMb = d.maxUploadMb;
  const pdfOnly = kind !== "supplementary";

  const upload = useMutation({
    mutationFn: () => uploadSubmissionFile(d.id, kind, file!, setProgress),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: subKeys.detail(d.id) });
      qc.invalidateQueries({ queryKey: subKeys.mine });
      qc.invalidateQueries({ queryKey: subKeys.conference(d.conferenceSlug) });
      onClose();
    },
    onError: (e) => {
      setProgress(null);
      setError(e instanceof ApiError ? (e.fields.file ?? e.fields.kind ?? e.message) : "Network error. Please check your connection and try again.");
    },
  });

  return (
    <Dialog
      open
      onClose={() => !upload.isPending && onClose()}
      title="Upload a new version"
      description="Earlier versions are kept and stay downloadable."
      footer={
        <>
          <Button variant="secondary" onClick={onClose} disabled={upload.isPending}>
            Cancel
          </Button>
          <Button
            loading={upload.isPending}
            disabled={!file}
            onClick={() => {
              setError(null);
              upload.mutate();
            }}
          >
            {upload.isPending && progress !== null && progress < 1 ? `Uploading ${Math.round(progress * 100)}%` : "Upload"}
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        {kinds.length > 1 ? (
          <SelectField
            label="File type"
            value={kind}
            disabled={upload.isPending}
            onChange={(e) => {
              setKind(e.target.value as SubFileKind);
              setFile(null);
              setError(null);
            }}
          >
            {kinds.map((k) => (
              <option key={k} value={k}>
                {FILE_KIND_LABELS[k]}
              </option>
            ))}
          </SelectField>
        ) : (
          <p className="text-sm">
            <span className="text-muted">File type: </span>
            <span className="font-medium">{FILE_KIND_LABELS[kind]}</span>
          </p>
        )}
        {kind === "paper" && d.blindReview === "double" && <DoubleBlindNotice />}
        <FileDropzone
          label={pdfOnly ? `${FILE_KIND_LABELS[kind]} (PDF)` : FILE_KIND_LABELS[kind]}
          file={file}
          maxMb={maxMb}
          pdfOnly={pdfOnly}
          disabled={upload.isPending}
          error={error}
          onChange={(f) => {
            setFile(f);
            setError(null);
          }}
          onReject={setError}
        />
      </div>
    </Dialog>
  );
}

function WithdrawDialog({ d, open, onClose }: { d: SubDetail; open: boolean; onClose: () => void }) {
  const qc = useQueryClient();
  const [error, setError] = useState<string | null>(null);
  const withdraw = useMutation({
    mutationFn: () => call(client.POST("/api/submissions/{submissionId}/withdraw", { params: { path: { submissionId: d.id } } })),
    onSuccess: (updated) => {
      qc.setQueryData(subKeys.detail(d.id), updated);
      qc.invalidateQueries({ queryKey: subKeys.mine });
      qc.invalidateQueries({ queryKey: subKeys.conference(d.conferenceSlug) });
      onClose();
    },
    onError: (e) => setError(e instanceof ApiError ? e.message : "Network error. Please try again."),
  });
  return (
    <ConfirmDialog
      open={open}
      onClose={() => {
        setError(null);
        onClose();
      }}
      onConfirm={() => withdraw.mutate()}
      title={`Withdraw submission #${d.number}?`}
      confirmLabel="Withdraw submission"
      danger
      loading={withdraw.isPending}
    >
      {error && <Alert kind="error">{error}</Alert>}
      <p>
        “{d.title}” will be withdrawn from {d.conferenceAcronym} and will no longer be reviewed. <strong>This cannot be undone.</strong>
      </p>
      <p className="text-muted">All authors and the conference chairs will be notified by email.</p>
    </ConfirmDialog>
  );
}

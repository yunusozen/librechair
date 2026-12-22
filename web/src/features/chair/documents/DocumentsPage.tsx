import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ExternalLink, FileText, ImageIcon, Link2, Mail, RotateCcw, Ban, Upload, Trash2, Eye } from "lucide-react";
import { ApiError, call, client } from "@/lib/api";
import { formatTimestamp } from "@/lib/dates";
import { cn } from "@/lib/cn";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardBody } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { ConfirmDialog } from "@/components/ui/dialog";
import { EmptyState } from "@/components/ui/empty-state";
import { Field } from "@/components/ui/field";
import { SectionHeading } from "@/components/ui/page-header";
import { Select } from "@/components/ui/select";
import { PageSpinner } from "@/components/ui/spinner";
import { Tabs } from "@/components/ui/tabs";
import { TextareaField } from "@/components/ui/textarea";
import { QueryError } from "@/features/conference/components";
import { useManagedSlug } from "../ManageLayout";
import { SearchBox, useToast } from "../review/components";
import {
  KIND_LABELS,
  deleteAsset,
  docKeys,
  errorText,
  fetchAsset,
  issuedQuery,
  placeholderToken,
  previewTemplate,
  templatesQuery,
  uploadAsset,
  type DocAsset,
  type DocIssued,
  type DocKind,
  type DocTemplate,
  type DocTemplateInput,
} from "./api";
import { CommitteeCertificates } from "./CommitteeCertificates";
import { ConferenceStatement } from "./ConferenceStatement";
import { PlaceholderList, copyText, insertAtCursor, monoTextarea } from "./editor-helpers";

type Tab = DocKind | "issued";
type Toast = ReturnType<typeof useToast>["show"];

const TABS: { value: Tab; label: string }[] = [
  { value: "acceptance_letter", label: "Acceptance letter" },
  { value: "certificate", label: "Certificate" },
  { value: "committee_certificate", label: "Committee certificate" },
  { value: "conference_statement", label: "Conference statement" },
  { value: "issued", label: "Issued documents" },
];

/** /conferences/$slug/manage/documents */
export function DocumentsPage() {
  const slug = useManagedSlug();
  const [tab, setTab] = useState<Tab>("acceptance_letter");
  const toast = useToast();
  const q = useQuery(templatesQuery(slug));

  return (
    <div className="space-y-5">
      <SectionHeading
        title="Documents"
        description="Acceptance letters, certificates and the conference statement are rendered to PDF from these templates. Every issued document has a public link and a verification page (also reachable from the QR code on the PDF)."
      />
      <Tabs label="Documents" items={TABS} value={tab} onChange={setTab} />
      {tab !== "issued" && q.isPending && <PageSpinner />}
      {tab !== "issued" && q.isError && <QueryError error={q.error} />}
      {q.data &&
        (["acceptance_letter", "certificate", "committee_certificate", "conference_statement"] as DocKind[]).map((kind) => {
          const t = q.data.find((x) => x.kind === kind);
          // Editors stay mounted (hidden) so unsaved edits survive switching tabs.
          return (
            <div key={kind} hidden={tab !== kind} className="space-y-5">
              {kind === "committee_certificate" && tab === kind && <CommitteeCertificates slug={slug} toast={toast.show} />}
              {kind === "conference_statement" && tab === kind && <ConferenceStatement slug={slug} toast={toast.show} />}
              {t ? (
                <TemplateEditor key={`${kind}:${t.isDefault ? "default" : (t.updatedAt ?? "saved")}`} slug={slug} template={t} toast={toast.show} />
              ) : (
                <Alert kind="error">This template could not be loaded.</Alert>
              )}
            </div>
          );
        })}
      {tab === "issued" && <IssuedDocuments slug={slug} toast={toast.show} />}
      {toast.node}
    </div>
  );
}

/* ------------------------------------------------------------------ */
/* Template editor                                                     */
/* ------------------------------------------------------------------ */

function toInput(t: DocTemplate): DocTemplateInput {
  return { html: t.html, css: t.css, landscape: t.landscape, signerName: t.signerName, signerTitle: t.signerTitle };
}

const isMobile = () => window.matchMedia("(max-width: 767px)").matches;

function TemplateEditor({ slug, template, toast }: { slug: string; template: DocTemplate; toast: Toast }) {
  const qc = useQueryClient();
  const kind = template.kind;
  const label = KIND_LABELS[kind];
  const [form, setForm] = useState<DocTemplateInput>(() => toInput(template));
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);
  const [confirmReset, setConfirmReset] = useState(false);
  const [lastFocus, setLastFocus] = useState<"html" | "css">("html");
  const htmlRef = useRef<HTMLTextAreaElement>(null);
  const cssRef = useRef<HTMLTextAreaElement>(null);

  const dirty = useMemo(() => JSON.stringify(form) !== JSON.stringify(toInput(template)), [form, template]);
  const set = <K extends keyof DocTemplateInput>(k: K, v: DocTemplateInput[K]) => {
    setForm((f) => ({ ...f, [k]: v }));
    if (fieldErrors[k]) setFieldErrors(({ [k]: _drop, ...rest }) => rest);
  };

  /* Preview */
  const [pdfUrl, setPdfUrl] = useState<string | null>(null);
  const [previewError, setPreviewError] = useState<string | null>(null);
  useEffect(() => () => void (pdfUrl && URL.revokeObjectURL(pdfUrl)), [pdfUrl]);
  const preview = useMutation({ mutationFn: (body: DocTemplateInput) => previewTemplate(slug, kind, body) });
  const onPreview = () => {
    setPreviewError(null);
    // Open the tab synchronously (popup blockers), then point it at the PDF once rendered.
    const win = isMobile() ? window.open("", "_blank") : null;
    preview.mutate(form, {
      onSuccess: (blob) => {
        const url = URL.createObjectURL(blob);
        if (win) win.location.href = url;
        setPdfUrl(url);
      },
      onError: (e) => {
        win?.close();
        if (e instanceof ApiError && e.status === 422 && Object.keys(e.fields).length) {
          setFieldErrors(e.fields);
          setPreviewError(Object.values(e.fields).join(" "));
        } else setPreviewError(errorText(e));
      },
    });
  };

  /* Save / reset */
  const save = useMutation({
    mutationFn: (body: DocTemplateInput) =>
      call(client.PUT("/api/conferences/{slug}/document-templates/{kind}", { params: { path: { slug, kind } }, body })),
    onSuccess: (saved) => {
      qc.setQueryData(docKeys.templates(slug), (old: DocTemplate[] | undefined) => old?.map((t) => (t.kind === kind ? saved : t)));
      toast(`${label} template saved.`);
    },
    onError: (e) => {
      if (e instanceof ApiError && Object.keys(e.fields).length) {
        setFieldErrors(e.fields);
        setFormError("The template could not be saved. Fix the error below.");
      } else setFormError(errorText(e));
    },
  });
  const reset = useMutation({
    mutationFn: () => call(client.DELETE("/api/conferences/{slug}/document-templates/{kind}", { params: { path: { slug, kind } } })),
    onSuccess: async () => {
      setConfirmReset(false);
      await qc.invalidateQueries({ queryKey: docKeys.templates(slug) });
      toast(`${label} template reset to the built-in default.`);
    },
    onError: (e) => {
      setConfirmReset(false);
      toast(errorText(e), "error");
    },
  });

  const placeholders = template.placeholders.map((p) => ({ token: placeholderToken(p.name), description: p.description }));
  const insert = (token: string) =>
    lastFocus === "css" ? insertAtCursor(cssRef.current, form.css, token, (v) => set("css", v)) : insertAtCursor(htmlRef.current, form.html, token, (v) => set("html", v));

  return (
    <div className="space-y-5">
      <form
        onSubmit={(e) => {
          e.preventDefault();
          setFormError(null);
          setFieldErrors({});
          save.mutate(form);
        }}
        className="space-y-5"
      >
        <Card>
          <CardBody className="space-y-5">
            <div className="flex flex-wrap items-start justify-between gap-3">
              <div>
                <h2 className="text-lg font-semibold">{label} template</h2>
                <p className="mt-0.5 text-sm text-muted">
                  {template.isDefault ? (
                    <Badge tone="neutral">Using the built-in default</Badge>
                  ) : (
                    <>Last saved {formatTimestamp(template.updatedAt)}</>
                  )}
                  {dirty && <span className="ml-2 text-accent">Unsaved changes</span>}
                </p>
              </div>
              <div className="flex flex-wrap gap-2">
                <Button type="button" variant="secondary" onClick={onPreview} loading={preview.isPending}>
                  <Eye className="size-4" aria-hidden />
                  Preview PDF
                </Button>
                <Button type="button" variant="secondary" onClick={() => setConfirmReset(true)} disabled={template.isDefault}>
                  <RotateCcw className="size-4" aria-hidden />
                  Reset to default
                </Button>
                <Button type="submit" loading={save.isPending} disabled={!dirty && !template.isDefault}>
                  Save
                </Button>
              </div>
            </div>

            <Alert kind="info">
              <p>
                Templates use Go template syntax: <code className="font-mono">{"{{.RecipientName}}"}</code> prints a value,{" "}
                <code className="font-mono">{"{{if .PaperTitle}}…{{end}}"}</code> shows text conditionally. Values are HTML-escaped
                automatically. The background and signature images below are embedded into the PDF, so no external links are needed.
                Preview renders your unsaved changes with sample data{kind === "conference_statement" ? ", except the statement, which uses the conference's real figures" : ""}.
              </p>
            </Alert>

            {formError && <Alert kind="error">{formError}</Alert>}

            <div className="grid gap-5 lg:grid-cols-[minmax(0,1fr)_18rem]">
              <div className="min-w-0 space-y-5">
                <TextareaField
                  ref={htmlRef}
                  label="HTML"
                  rows={22}
                  spellCheck={false}
                  value={form.html}
                  onChange={(e) => set("html", e.target.value)}
                  onFocus={() => setLastFocus("html")}
                  error={fieldErrors.html}
                  hint="The body of the document. Do not include <html> or <head>; styles go in the CSS field."
                  className={monoTextarea}
                />
                <TextareaField
                  ref={cssRef}
                  label="CSS"
                  rows={10}
                  spellCheck={false}
                  value={form.css}
                  onChange={(e) => set("css", e.target.value)}
                  onFocus={() => setLastFocus("css")}
                  error={fieldErrors.css}
                  className={monoTextarea}
                />
              </div>
              <PlaceholderList items={placeholders} onInsert={insert} target={lastFocus === "css" ? "CSS" : "HTML"} className="self-start lg:sticky lg:top-4" />
            </div>

            <div className="grid gap-4 sm:grid-cols-2">
              <Field label="Signer name" value={form.signerName} onChange={(e) => set("signerName", e.target.value)} error={fieldErrors.signerName} hint="Printed under the signature." />
              <Field label="Signer title" value={form.signerTitle} onChange={(e) => set("signerTitle", e.target.value)} error={fieldErrors.signerTitle} hint="For example: General Chair" />
            </div>
            <Checkbox toggle label="Landscape" description="Render the page in landscape orientation (common for certificates)." checked={form.landscape} onChange={(e) => set("landscape", e.target.checked)} />
          </CardBody>
        </Card>
      </form>

      <Card>
        <CardBody className="space-y-4">
          <div>
            <h3 className="font-semibold">Images</h3>
            <p className="text-sm text-muted">PNG or JPEG, up to 5 MB. Images are saved immediately and kept when the template is reset.</p>
          </div>
          <div className="grid gap-4 sm:grid-cols-2">
            <AssetSlot slug={slug} kind={kind} asset="background" has={template.hasBackground} toast={toast} title="Background" description="Full-page letterhead or frame behind the content." />
            <AssetSlot slug={slug} kind={kind} asset="signature" has={template.hasSignature} toast={toast} title="Signature" description="Shown above the signer name." />
          </div>
        </CardBody>
      </Card>

      {(previewError || pdfUrl || preview.isPending) && (
        <Card>
          <CardBody className="space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h3 className="font-semibold">Preview</h3>
              {pdfUrl && (
                <a href={pdfUrl} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1 text-sm text-brand hover:underline">
                  Open in new tab <ExternalLink className="size-3.5" aria-hidden />
                </a>
              )}
            </div>
            {previewError && <Alert kind="error">{previewError}</Alert>}
            {pdfUrl && !previewError && (
              <iframe title={`${label} preview`} src={pdfUrl} className={cn("hidden w-full rounded-md border border-line bg-paper md:block", form.landscape ? "h-[70vh]" : "h-[85vh]")} />
            )}
            {pdfUrl && !previewError && <p className="text-sm text-muted md:hidden">The preview opened in a new tab.</p>}
            {preview.isPending && <p className="text-sm text-muted">Rendering…</p>}
          </CardBody>
        </Card>
      )}

      <ConfirmDialog
        open={confirmReset}
        onClose={() => setConfirmReset(false)}
        onConfirm={() => reset.mutate()}
        loading={reset.isPending}
        danger
        title={`Reset the ${label.toLowerCase()} template?`}
        confirmLabel="Reset to default"
      >
        <p>Your HTML, CSS and signer details are replaced by the built-in default. Uploaded images are kept. This cannot be undone.</p>
      </ConfirmDialog>
    </div>
  );
}

/* ------------------------------------------------------------------ */
/* Image asset slot                                                    */
/* ------------------------------------------------------------------ */

const MAX_BYTES = 5 * 1024 * 1024;

function AssetSlot({
  slug,
  kind,
  asset,
  has,
  toast,
  title,
  description,
}: {
  slug: string;
  kind: DocKind;
  asset: DocAsset;
  has: boolean;
  toast: Toast;
  title: string;
  description: string;
}) {
  const qc = useQueryClient();
  const input = useRef<HTMLInputElement>(null);
  const [version, setVersion] = useState(0);
  const [thumb, setThumb] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [confirmRemove, setConfirmRemove] = useState(false);

  useEffect(() => {
    if (!has) {
      setThumb(null);
      return;
    }
    let url: string | null = null;
    let cancelled = false;
    fetchAsset(slug, kind, asset)
      .then((blob) => {
        if (cancelled) return;
        url = URL.createObjectURL(blob);
        setThumb(url);
      })
      .catch(() => !cancelled && setThumb(null));
    return () => {
      cancelled = true;
      if (url) URL.revokeObjectURL(url);
    };
  }, [slug, kind, asset, has, version]);

  const changed = async () => {
    setVersion((v) => v + 1);
    await qc.invalidateQueries({ queryKey: docKeys.templates(slug) });
  };
  const upload = useMutation({
    mutationFn: (file: File) => uploadAsset(slug, kind, asset, file),
    onSuccess: async () => {
      await changed();
      toast(`${title} image uploaded.`);
    },
    onError: (e) => setError(errorText(e)),
  });
  const remove = useMutation({
    mutationFn: () => deleteAsset(slug, kind, asset),
    onSuccess: async () => {
      setConfirmRemove(false);
      await changed();
      toast(`${title} image removed.`);
    },
    onError: (e) => {
      setConfirmRemove(false);
      setError(errorText(e));
    },
  });

  const onFile = (file: File | undefined) => {
    setError(null);
    if (!file) return;
    if (!["image/png", "image/jpeg"].includes(file.type)) return setError("Choose a PNG or JPEG image.");
    if (file.size > MAX_BYTES) return setError("The image is larger than 5 MB.");
    upload.mutate(file);
  };

  return (
    <div className="space-y-2 rounded-lg border border-line p-3">
      <div>
        <p className="text-sm font-medium">{title}</p>
        <p className="text-xs text-muted">{description}</p>
      </div>
      <div className="grid h-32 place-items-center overflow-hidden rounded-md border border-dashed border-line bg-paper">
        {has && thumb ? (
          <img src={thumb} alt={`Current ${title.toLowerCase()} image`} className="max-h-full max-w-full object-contain" />
        ) : (
          <span className="flex flex-col items-center gap-1 text-xs text-muted">
            <ImageIcon className="size-5" aria-hidden />
            {has ? "Loading…" : "No image"}
          </span>
        )}
      </div>
      {error && <p className="text-sm text-danger">{error}</p>}
      <div className="flex flex-wrap gap-2">
        <input
          ref={input}
          type="file"
          accept="image/png,image/jpeg"
          className="sr-only"
          tabIndex={-1}
          aria-hidden
          onChange={(e) => {
            onFile(e.target.files?.[0]);
            e.target.value = "";
          }}
        />
        <Button type="button" variant="secondary" className="h-9" onClick={() => input.current?.click()} loading={upload.isPending}>
          <Upload className="size-4" aria-hidden />
          {has ? "Replace" : "Upload"}
        </Button>
        {has && (
          <Button type="button" variant="ghost" className="h-9 text-danger" onClick={() => setConfirmRemove(true)}>
            <Trash2 className="size-4" aria-hidden />
            Remove
          </Button>
        )}
      </div>
      <ConfirmDialog
        open={confirmRemove}
        onClose={() => setConfirmRemove(false)}
        onConfirm={() => remove.mutate()}
        loading={remove.isPending}
        danger
        title={`Remove the ${title.toLowerCase()} image?`}
        confirmLabel="Remove"
      >
        <p>Documents issued from now on will be rendered without it. Already issued PDFs are not changed.</p>
      </ConfirmDialog>
    </div>
  );
}

/* ------------------------------------------------------------------ */
/* Issued documents                                                    */
/* ------------------------------------------------------------------ */

function IssuedDocuments({ slug, toast }: { slug: string; toast: Toast }) {
  const qc = useQueryClient();
  const [kind, setKind] = useState<DocKind | "">("");
  const [search, setSearch] = useState("");
  const [revokeTarget, setRevokeTarget] = useState<DocIssued | null>(null);
  const q = useQuery(issuedQuery(slug, kind));

  const rows = useMemo(() => {
    const needle = search.trim().toLowerCase();
    const num = needle.replace(/^#/, "");
    return (q.data ?? []).filter(
      (d) =>
        !needle ||
        d.recipientName.toLowerCase().includes(needle) ||
        d.recipientEmail.toLowerCase().includes(needle) ||
        d.title.toLowerCase().includes(needle) ||
        String(d.number) === num,
    );
  }, [q.data, search]);

  const invalidate = () => qc.invalidateQueries({ queryKey: [...docKeys.all(slug), "issued"] });
  const resend = useMutation({
    mutationFn: (d: DocIssued) => call(client.POST("/api/documents/{documentId}/resend", { params: { path: { documentId: d.id } } })),
    onSuccess: (_r, d) => {
      toast(`Email to ${d.recipientName} queued.`);
      void invalidate();
    },
    onError: (e, d) =>
      toast(e instanceof ApiError && e.status === 409 ? `${d.recipientName}'s document is revoked and cannot be sent.` : `Could not resend: ${errorText(e)}`, "error"),
  });
  const revoke = useMutation({
    mutationFn: (d: DocIssued) => call(client.POST("/api/documents/{documentId}/revoke", { params: { path: { documentId: d.id } } })),
    onSuccess: (_r, d) => {
      setRevokeTarget(null);
      toast(`Document of ${d.recipientName} revoked.`);
      void invalidate();
    },
    onError: (e) => {
      setRevokeTarget(null);
      toast(`Could not revoke: ${errorText(e)}`, "error");
    },
  });
  const copyVerify = async (d: DocIssued) => {
    const ok = await copyText(d.verifyUrl);
    toast(ok ? "Verification link copied." : "Could not copy the link.", ok ? "success" : "error");
  };

  const actions = (d: DocIssued) => (
    <div className="flex flex-wrap items-center gap-1">
      <IconAction label="Open PDF" href={d.revoked ? undefined : d.publicUrl} disabled={d.revoked}>
        <FileText className="size-4" aria-hidden />
      </IconAction>
      <IconAction label="Copy verification link" onClick={() => void copyVerify(d)}>
        <Link2 className="size-4" aria-hidden />
      </IconAction>
      <IconAction label="Resend email" onClick={() => resend.mutate(d)} disabled={d.revoked || d.kind === "conference_statement" || (resend.isPending && resend.variables?.id === d.id)}>
        <Mail className="size-4" aria-hidden />
      </IconAction>
      <IconAction label="Revoke" onClick={() => setRevokeTarget(d)} disabled={d.revoked} danger>
        <Ban className="size-4" aria-hidden />
      </IconAction>
    </div>
  );

  return (
    <div className="space-y-4">
      <div className="flex flex-col gap-3 sm:flex-row">
        <div className="min-w-0 flex-1">
          <SearchBox value={search} onChange={setSearch} placeholder="Search by recipient, email, title or #number" label="Search documents" />
        </div>
        <Select aria-label="Filter by kind" value={kind} onChange={(e) => setKind(e.target.value as DocKind | "")} className="sm:w-56">
          <option value="">All kinds</option>
          <option value="acceptance_letter">Acceptance letters</option>
          <option value="certificate">Certificates</option>
          <option value="committee_certificate">Committee certificates</option>
          <option value="conference_statement">Conference statements</option>
        </Select>
      </div>

      {q.isPending ? (
        <PageSpinner />
      ) : q.isError ? (
        <Alert kind="error">{errorText(q.error)}</Alert>
      ) : q.data.length === 0 ? (
        <EmptyState icon={<FileText />} title="No documents issued yet">
          Acceptance letters are issued when acceptances are notified; certificates are issued for papers marked as presented.
        </EmptyState>
      ) : rows.length === 0 ? (
        <p className="py-8 text-center text-sm text-muted">No documents match.</p>
      ) : (
        <>
          <p className="text-sm text-muted" aria-live="polite">
            Showing {rows.length} of {q.data.length}
          </p>
          {/* Table (large screens) */}
          <div className="hidden overflow-x-auto rounded-xl border border-line bg-surface lg:block">
            <table className="w-full text-sm">
              <thead className="border-b border-line bg-paper/60 text-left text-xs uppercase tracking-wide text-muted">
                <tr>
                  <th className="px-4 py-2.5 font-medium">Recipient</th>
                  <th className="px-3 py-2.5 font-medium">Kind</th>
                  <th className="px-3 py-2.5 font-medium">Paper</th>
                  <th className="px-3 py-2.5 font-medium">Issued</th>
                  <th className="px-3 py-2.5 font-medium">Emailed</th>
                  <th className="px-3 py-2.5 text-right font-medium">Downloads</th>
                  <th className="px-3 py-2.5 font-medium">Status</th>
                  <th className="px-3 py-2.5 font-medium">
                    <span className="sr-only">Actions</span>
                  </th>
                </tr>
              </thead>
              <tbody className="divide-y divide-line">
                {rows.map((d) => (
                  <tr key={d.id} className={cn(d.revoked && "text-muted")}>
                    <td className="max-w-64 px-4 py-2.5">
                      <div className="truncate font-medium text-ink">{d.recipientName}</div>
                      <div className="truncate text-xs text-muted">{d.recipientEmail}</div>
                    </td>
                    <td className="whitespace-nowrap px-3 py-2.5">{KIND_LABELS[d.kind]}</td>
                    <td className="max-w-72 px-3 py-2.5">
                      {d.submissionId ? (
                        <>
                          <span className="tabular-nums">#{d.number}</span> <span className="text-muted" title={d.title}>{truncate(d.title, 60)}</span>
                        </>
                      ) : (
                        <span className="text-muted">{d.kind === "conference_statement" ? "—" : (d.role ?? "Committee")}</span>
                      )}
                    </td>
                    <td className="whitespace-nowrap px-3 py-2.5">{formatTimestamp(d.issuedAt)}</td>
                    <td className="whitespace-nowrap px-3 py-2.5">{d.emailedAt ? formatTimestamp(d.emailedAt) : <span className="text-muted">Not emailed</span>}</td>
                    <td className="px-3 py-2.5 text-right tabular-nums">{d.downloadCount}</td>
                    <td className="px-3 py-2.5">
                      <StatusBadge revoked={d.revoked} />
                    </td>
                    <td className="px-3 py-2">{actions(d)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          {/* Cards (small screens) */}
          <ul className="space-y-3 lg:hidden">
            {rows.map((d) => (
              <li key={d.id}>
                <Card className="p-4">
                  <div className="flex items-start justify-between gap-3">
                    <div className="min-w-0">
                      <p className="truncate font-medium">{d.recipientName}</p>
                      <p className="truncate text-xs text-muted">{d.recipientEmail}</p>
                    </div>
                    <StatusBadge revoked={d.revoked} />
                  </div>
                  <p className="mt-2 text-sm">
                    <span className="font-medium">{KIND_LABELS[d.kind]}</span> · {d.submissionId ? `#${d.number} ${d.title}` : d.kind === "conference_statement" ? "Whole conference" : (d.role ?? "Committee")}
                  </p>
                  <dl className="mt-2 grid grid-cols-3 gap-2 text-xs">
                    <div>
                      <dt className="text-muted">Issued</dt>
                      <dd>{formatTimestamp(d.issuedAt)}</dd>
                    </div>
                    <div>
                      <dt className="text-muted">Emailed</dt>
                      <dd>{d.emailedAt ? formatTimestamp(d.emailedAt) : "No"}</dd>
                    </div>
                    <div>
                      <dt className="text-muted">Downloads</dt>
                      <dd className="tabular-nums">{d.downloadCount}</dd>
                    </div>
                  </dl>
                  <div className="mt-3 border-t border-line pt-2">{actions(d)}</div>
                </Card>
              </li>
            ))}
          </ul>
        </>
      )}

      <ConfirmDialog
        open={!!revokeTarget}
        onClose={() => setRevokeTarget(null)}
        onConfirm={() => revokeTarget && revoke.mutate(revokeTarget)}
        loading={revoke.isPending}
        danger
        title="Revoke this document?"
        confirmLabel="Revoke"
      >
        {revokeTarget && (
          <p>
            The {KIND_LABELS[revokeTarget.kind].toLowerCase()} for <strong>{revokeTarget.recipientName}</strong>
            {revokeTarget.submissionId ? ` (#${revokeTarget.number})` : ""} will no longer be
            downloadable, and its verification page will show it as revoked. This cannot be undone; issue a new document instead if needed.
          </p>
        )}
      </ConfirmDialog>
    </div>
  );
}

function truncate(s: string, n: number) {
  return s.length > n ? s.slice(0, n - 1) + "…" : s;
}

function StatusBadge({ revoked }: { revoked: boolean }) {
  return revoked ? <Badge tone="danger">Revoked</Badge> : <Badge tone="success">Valid</Badge>;
}

function IconAction({
  label,
  onClick,
  href,
  disabled,
  danger,
  children,
}: {
  label: string;
  onClick?: () => void;
  href?: string;
  disabled?: boolean;
  danger?: boolean;
  children: ReactNode;
}) {
  const cls = cn(
    "grid size-8 place-items-center rounded-md text-muted transition-colors hover:bg-paper hover:text-ink",
    danger && "hover:bg-danger-soft hover:text-danger",
    disabled && "pointer-events-none opacity-40",
  );
  if (href && !disabled)
    return (
      <a href={href} target="_blank" rel="noreferrer" className={cls} aria-label={label} title={label}>
        {children}
      </a>
    );
  return (
    <button type="button" onClick={onClick} disabled={disabled} className={cls} aria-label={label} title={label}>
      {children}
    </button>
  );
}

import { useMemo, useRef, useState, type ReactNode } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, ChevronLeft, ChevronRight, Inbox, Mail, Paperclip, RotateCcw, Send, Users } from "lucide-react";
import { ApiError, call, client } from "@/lib/api";
import { formatTimestamp } from "@/lib/dates";
import { cn } from "@/lib/cn";
import { Alert } from "@/components/ui/alert";
import { Badge, type BadgeTone } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardBody } from "@/components/ui/card";
import { ConfirmDialog, Dialog } from "@/components/ui/dialog";
import { EmptyState } from "@/components/ui/empty-state";
import { Field } from "@/components/ui/field";
import { SectionHeading } from "@/components/ui/page-header";
import { Select, SelectField } from "@/components/ui/select";
import { PageSpinner } from "@/components/ui/spinner";
import { Tabs } from "@/components/ui/tabs";
import { TextareaField } from "@/components/ui/textarea";
import { QueryError } from "@/features/conference/components";
import { useManagedSlug } from "../ManageLayout";
import { SearchBox, useToast } from "../review/components";
import { PlaceholderList, insertAtCursor, monoTextarea, useDebounced } from "../documents/editor-helpers";
import {
  AUDIENCES,
  ANNOUNCEMENT_PLACEHOLDERS,
  BULK_PLACEHOLDERS,
  PAGE_SIZE,
  STATUS_LABELS,
  announcementQuery,
  detailQuery,
  errorText,
  logQuery,
  mailKeys,
  parseRecipients,
  previewQuery,
  templatesQuery,
  type MailAudience,
  type MailLogItem,
  type MailStatus,
  type MailTemplate,
  type MailTemplateInput,
} from "./api";

type Tab = "templates" | "send" | "log";
type Toast = ReturnType<typeof useToast>["show"];

const TABS: { value: Tab; label: string }[] = [
  { value: "templates", label: "Templates" },
  { value: "send", label: "Send email" },
  { value: "log", label: "Log" },
];

/** /conferences/$slug/manage/emails */
export function EmailsPage() {
  const slug = useManagedSlug();
  const [tab, setTab] = useState<Tab>("templates");
  const toast = useToast();
  return (
    <div className="space-y-5">
      <SectionHeading title="Emails" description="Customise the emails the conference sends, write to a group of people, and see every email that was sent." />
      <Tabs label="Emails" items={TABS} value={tab} onChange={setTab} />
      {/* Templates and Send keep their state when switching tabs. */}
      <div hidden={tab !== "templates"}>
        <TemplatesTab slug={slug} toast={toast.show} />
      </div>
      <div hidden={tab !== "send"}>
        <SendTab slug={slug} toast={toast.show} />
      </div>
      {tab === "log" && <LogTab slug={slug} />}
      {toast.node}
    </div>
  );
}

/* ------------------------------------------------------------------ */
/* Templates                                                           */
/* ------------------------------------------------------------------ */

function TemplatesTab({ slug, toast }: { slug: string; toast: Toast }) {
  const q = useQuery(templatesQuery(slug));
  const [selected, setSelected] = useState<string | null>(null);

  if (q.isPending) return <PageSpinner />;
  if (q.isError) return <QueryError error={q.error} />;
  if (q.data.length === 0) return <EmptyState icon={<Mail />} title="No email templates" />;
  const current = q.data.find((t) => t.key === selected) ?? null;

  return (
    <div className="grid gap-5 lg:grid-cols-[18rem_minmax(0,1fr)]">
      <ul className={cn("space-y-1.5", current && "hidden lg:block")} aria-label="Email templates">
        {q.data.map((t) => (
          <li key={t.key}>
            <button
              type="button"
              onClick={() => setSelected(t.key)}
              aria-current={t.key === selected || undefined}
              className={cn(
                "w-full rounded-lg border px-3 py-2.5 text-left transition-colors",
                t.key === selected ? "border-brand bg-brand-soft" : "border-line bg-surface hover:bg-paper",
              )}
            >
              <span className="flex items-start justify-between gap-2">
                <span className="text-sm font-medium">{t.name}</span>
                {t.overridden && <Badge tone="accent">Customised</Badge>}
              </span>
              <span className="mt-0.5 block text-xs text-muted">{t.description}</span>
              <span className="mt-1 flex items-center gap-1 text-xs text-muted">
                <Users className="size-3 shrink-0" aria-hidden />
                {t.recipients}
              </span>
            </button>
          </li>
        ))}
      </ul>
      <div className={cn("min-w-0", !current && "hidden lg:block")}>
        {current ? (
          <TemplateEditor
            key={`${current.key}:${current.overridden ? (current.updatedAt ?? "custom") : "default"}`}
            slug={slug}
            template={current}
            toast={toast}
            onBack={() => setSelected(null)}
          />
        ) : (
          <EmptyState icon={<Mail />} title="Select a template">
            Choose an email on the left to view and customise its subject and text.
          </EmptyState>
        )}
      </div>
    </div>
  );
}

function TemplateEditor({ slug, template, toast, onBack }: { slug: string; template: MailTemplate; toast: Toast; onBack: () => void }) {
  const qc = useQueryClient();
  const key = template.key;
  const [form, setForm] = useState<MailTemplateInput>({ subject: template.subject, body: template.body });
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);
  const [confirmReset, setConfirmReset] = useState(false);
  const [focus, setFocus] = useState<"subject" | "body">("body");
  const subjectRef = useRef<HTMLInputElement>(null);
  const bodyRef = useRef<HTMLTextAreaElement>(null);

  const dirty = form.subject !== template.subject || form.body !== template.body;
  const set = (k: keyof MailTemplateInput, v: string) => {
    setForm((f) => ({ ...f, [k]: v }));
    if (errors[k]) setErrors(({ [k]: _drop, ...rest }) => rest);
  };

  const debounced = useDebounced(form, 500);
  const preview = useQuery(previewQuery(slug, key, debounced));
  const previewFieldErrors = preview.error instanceof ApiError ? preview.error.fields : {};

  const save = useMutation({
    mutationFn: (body: MailTemplateInput) => call(client.PUT("/api/conferences/{slug}/email-templates/{key}", { params: { path: { slug, key } }, body })),
    onSuccess: (saved) => {
      qc.setQueryData(mailKeys.templates(slug), (old: MailTemplate[] | undefined) => old?.map((t) => (t.key === key ? saved : t)));
      toast(`"${template.name}" saved.`);
    },
    onError: (e) => {
      if (e instanceof ApiError && Object.keys(e.fields).length) {
        setErrors(e.fields);
        setFormError(null);
      } else setFormError(errorText(e));
    },
  });
  const reset = useMutation({
    mutationFn: () => call(client.DELETE("/api/conferences/{slug}/email-templates/{key}", { params: { path: { slug, key } } })),
    onSuccess: async () => {
      setConfirmReset(false);
      await qc.invalidateQueries({ queryKey: mailKeys.templates(slug) });
      toast(`"${template.name}" reset to the default text.`);
    },
    onError: (e) => {
      setConfirmReset(false);
      toast(errorText(e), "error");
    },
  });

  const insert = (token: string) =>
    focus === "subject"
      ? insertAtCursor(subjectRef.current, form.subject, token, (v) => set("subject", v))
      : insertAtCursor(bodyRef.current, form.body, token, (v) => set("body", v));

  return (
    <div className="space-y-4">
      <button type="button" onClick={onBack} className="inline-flex items-center gap-1 text-sm text-brand hover:underline lg:hidden">
        <ArrowLeft className="size-4" aria-hidden /> All templates
      </button>
      <Card>
        <CardBody className="space-y-4">
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div className="min-w-0">
              <h2 className="text-lg font-semibold">{template.name}</h2>
              <p className="text-sm text-muted">{template.description}</p>
              <p className="mt-1 text-xs text-muted">
                To: {template.recipients}
                {template.overridden ? <> · Customised {formatTimestamp(template.updatedAt)}</> : " · Default text"}
                {dirty && <span className="ml-2 text-accent">Unsaved changes</span>}
              </p>
            </div>
            <div className="flex flex-wrap gap-2">
              <Button type="button" variant="secondary" onClick={() => setConfirmReset(true)} disabled={!template.overridden}>
                <RotateCcw className="size-4" aria-hidden />
                Reset to default
              </Button>
              <Button
                type="button"
                loading={save.isPending}
                disabled={!dirty}
                onClick={() => {
                  setFormError(null);
                  setErrors({});
                  save.mutate(form);
                }}
              >
                Save
              </Button>
            </div>
          </div>
          {formError && <Alert kind="error">{formError}</Alert>}
          <div className="grid gap-4 xl:grid-cols-[minmax(0,1fr)_16rem]">
            <div className="min-w-0 space-y-4">
              <Field
                ref={subjectRef}
                label="Subject"
                value={form.subject}
                onChange={(e) => set("subject", e.target.value)}
                onFocus={() => setFocus("subject")}
                error={errors.subject}
              />
              <TextareaField
                ref={bodyRef}
                label="Body"
                rows={16}
                spellCheck={false}
                value={form.body}
                onChange={(e) => set("body", e.target.value)}
                onFocus={() => setFocus("body")}
                error={errors.body}
                hint="Plain text. Go template syntax: {{.Title}} prints a value; {{if .X}}…{{end}} shows text conditionally."
                className={monoTextarea}
              />
            </div>
            <PlaceholderList
              items={template.placeholders.map((p) => ({ token: p.name, description: p.description }))}
              onInsert={insert}
              target={focus === "subject" ? "subject" : "body"}
              className="self-start"
            />
          </div>
        </CardBody>
      </Card>

      <section aria-label="Preview" className="space-y-2">
        <div className="flex items-center justify-between">
          <h3 className="font-semibold">Preview</h3>
          <span className="text-xs text-muted">{preview.isFetching ? "Updating…" : "Rendered with sample data"}</span>
        </div>
        {preview.isError ? (
          <Alert kind="error">
            {Object.keys(previewFieldErrors).length ? (
              <ul className="space-y-1">
                {Object.entries(previewFieldErrors).map(([f, m]) => (
                  <li key={f}>
                    <span className="font-medium capitalize">{f}:</span> {m}
                  </li>
                ))}
              </ul>
            ) : (
              errorText(preview.error)
            )}
          </Alert>
        ) : preview.data ? (
          <EmailCard subject={preview.data.subject} body={preview.data.body} className={cn(preview.isFetching && "opacity-70")} />
        ) : (
          <p className="text-sm text-muted">Rendering…</p>
        )}
      </section>

      <ConfirmDialog
        open={confirmReset}
        onClose={() => setConfirmReset(false)}
        onConfirm={() => reset.mutate()}
        loading={reset.isPending}
        danger
        title="Reset to the default text?"
        confirmLabel="Reset to default"
      >
        <p>
          Your customised subject and body of <strong>{template.name}</strong> are removed and the default text is used again.
        </p>
      </ConfirmDialog>
    </div>
  );
}

function EmailCard({ subject, body, meta, className }: { subject: string; body: string; meta?: ReactNode; className?: string }) {
  return (
    <div className={cn("overflow-hidden rounded-xl border border-line bg-surface transition-opacity", className)}>
      <div className="border-b border-line bg-paper/60 px-4 py-3">
        {meta}
        <p className="font-medium break-words">{subject || <span className="text-muted">(no subject)</span>}</p>
      </div>
      <pre className="max-h-[60vh] overflow-auto whitespace-pre-wrap break-words px-4 py-3 font-sans text-sm leading-6">{body}</pre>
    </div>
  );
}

/* ------------------------------------------------------------------ */
/* Bulk email                                                          */
/* ------------------------------------------------------------------ */

interface BulkResult {
  recipients: number;
  sample: string[];
  sent: boolean;
  skippedSuppressed?: number;
  skippedAlreadySent?: number;
  invalid?: string[];
}

function SendTab({ slug, toast }: { slug: string; toast: Toast }) {
  const qc = useQueryClient();
  const [audience, setAudience] = useState<MailAudience>("all_authors");
  const [subject, setSubject] = useState("");
  const [body, setBody] = useState("");
  const [listText, setListText] = useState("");
  const [country, setCountry] = useState("");
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [formError, setFormError] = useState<string | null>(null);
  const [check, setCheck] = useState<{ sig: string; result: BulkResult } | null>(null);
  const [confirm, setConfirm] = useState(false);
  const [focus, setFocus] = useState<"subject" | "body">("body");
  const subjectRef = useRef<HTMLInputElement>(null);
  const bodyRef = useRef<HTMLTextAreaElement>(null);

  const external = audience === "external_list";
  const recipients = useMemo(() => (external ? parseRecipients(listText) : []), [external, listText]);
  const byCountry = !external && audience !== "pc_members" && audience !== "pending_reviewers";
  const countryFilter = byCountry ? country.trim() : "";
  const sig = JSON.stringify([audience, subject, body, recipients, countryFilter]);
  const checked = check && check.sig === sig ? check.result : null;
  const audienceInfo = AUDIENCES.find((a) => a.value === audience);

  const bulk = useMutation({
    mutationFn: (dryRun: boolean) =>
      call(client.POST("/api/conferences/{slug}/emails/bulk", { params: { path: { slug } }, body: { audience, subject, body, dryRun, ...(external ? { recipients } : {}), ...(countryFilter ? { country: countryFilter } : {}) } })),
    onMutate: () => {
      setErrors({});
      setFormError(null);
    },
    onError: (e) => {
      setConfirm(false);
      if (e instanceof ApiError && Object.keys(e.fields).length) setErrors(e.fields);
      else setFormError(errorText(e));
    },
  });

  const onCheck = () =>
    bulk.mutate(true, {
      onSuccess: (r) => setCheck({ sig, result: r }),
    });
  const onSend = () =>
    bulk.mutate(false, {
      onSuccess: (r) => {
        setConfirm(false);
        setCheck(null);
        setSubject("");
        setBody("");
        setListText("");
        void qc.invalidateQueries({ queryKey: [...mailKeys.all(slug), "log"] });
        void qc.invalidateQueries({ queryKey: [...mailKeys.all(slug), "announcements"] });
        toast(
          external
            ? `Announcement queued for ${r.recipients} ${r.recipients === 1 ? "recipient" : "recipients"}; it goes out gradually.`
            : `Email queued for ${r.recipients} ${r.recipients === 1 ? "recipient" : "recipients"}.`,
        );
      },
    });

  const set = (k: "subject" | "body", v: string) => {
    (k === "subject" ? setSubject : setBody)(v);
    if (errors[k]) setErrors(({ [k]: _drop, ...rest }) => rest);
  };
  const insert = (token: string) =>
    focus === "subject" ? insertAtCursor(subjectRef.current, subject, token, (v) => set("subject", v)) : insertAtCursor(bodyRef.current, body, token, (v) => set("body", v));
  const ready = subject.trim() !== "" && body.trim() !== "" && (!external || recipients.length > 0);

  return (
    <Card>
      <CardBody className="space-y-4">
        <p className="text-sm text-muted">Each recipient gets an individual email; nobody sees the other recipients.</p>
        {formError && <Alert kind="error">{formError}</Alert>}
        <SelectField
          label="Audience"
          value={audience}
          onChange={(e) => setAudience(e.target.value as MailAudience)}
          error={errors.audience}
          hint={audienceInfo?.hint}
          className="max-w-md"
        >
          {AUDIENCES.map((a) => (
            <option key={a.value} value={a.value}>
              {a.label}
            </option>
          ))}
        </SelectField>
        {byCountry && (
          <div className="max-w-md">
            <Field
              label="Country (optional)"
              value={country}
              onChange={(e) => setCountry(e.target.value)}
              error={errors.country}
              placeholder="Türkiye"
              hint="Only the listed authors from this country. Leave empty for everyone in the audience."
            />
          </div>
        )}
        {external && (
          <>
            <AnnouncementProgress slug={slug} />
            <TextareaField
              label="Recipients"
              required
              rows={8}
              value={listText}
              onChange={(e) => setListText(e.target.value)}
              error={errors.recipients}
              hint={`One person per line: "email,name" (CSV, or rows pasted from a spreadsheet). The name fills {{.Name}}; without one, "colleague" is used. ${recipients.length} ${recipients.length === 1 ? "address" : "addresses"} read.`}
              className={monoTextarea}
              placeholder={"ada@uni.edu.tr,Prof. Dr. Ada Lovelace\nalan@uni.edu.tr,Dr. Alan Turing"}
            />
          </>
        )}
        <div className="grid gap-4 xl:grid-cols-[minmax(0,1fr)_16rem]">
          <div className="min-w-0 space-y-4">
            <Field ref={subjectRef} label="Subject" required value={subject} onChange={(e) => set("subject", e.target.value)} onFocus={() => setFocus("subject")} error={errors.subject} />
            <TextareaField
              ref={bodyRef}
              label="Body"
              required
              rows={14}
              value={body}
              onChange={(e) => set("body", e.target.value)}
              onFocus={() => setFocus("body")}
              error={errors.body}
              hint="Plain text."
              className={monoTextarea}
            />
          </div>
          <PlaceholderList items={external ? ANNOUNCEMENT_PLACEHOLDERS : BULK_PLACEHOLDERS} onInsert={insert} target={focus} className="self-start" />
        </div>

        {checked && (
          <div className="rounded-lg border border-line bg-paper/60 p-3 text-sm" aria-live="polite">
            {external && <ExternalSummary result={checked} />}
            {checked.recipients === 0 ? (
              <p>{external ? "Nobody left to send to." : "Nobody is in this audience right now."}</p>
            ) : (
              <>
                <p>
                  <span className="font-semibold tabular-nums">{checked.recipients}</span> {checked.recipients === 1 ? "recipient" : "recipients"}
                  {checked.sample.length > 0 && checked.sample.length < checked.recipients ? `, for example:` : ":"}
                </p>
                <ul className="mt-1 flex flex-wrap gap-1.5">
                  {checked.sample.map((s) => (
                    <li key={s} className="rounded-full border border-line bg-surface px-2 py-0.5 text-xs">
                      {s}
                    </li>
                  ))}
                  {checked.sample.length < checked.recipients && <li className="px-1 py-0.5 text-xs text-muted">and {checked.recipients - checked.sample.length} more</li>}
                </ul>
              </>
            )}
          </div>
        )}

        <div className="flex flex-wrap gap-2">
          <Button type="button" variant="secondary" onClick={onCheck} disabled={!ready} loading={bulk.isPending && bulk.variables === true}>
            <Users className="size-4" aria-hidden />
            Check recipients
          </Button>
          <Button type="button" onClick={() => setConfirm(true)} disabled={!ready || !checked || checked.recipients === 0}>
            <Send className="size-4" aria-hidden />
            {checked ? `Send to ${checked.recipients} ${checked.recipients === 1 ? "recipient" : "recipients"}` : "Send"}
          </Button>
        </div>
        {!checked && ready && <p className="text-xs text-muted">Check the recipients before sending.</p>}
      </CardBody>
      <ConfirmDialog
        open={confirm}
        onClose={() => setConfirm(false)}
        onConfirm={onSend}
        loading={bulk.isPending && bulk.variables === false}
        title="Send this email?"
        confirmLabel={checked ? `Send to ${checked.recipients}` : "Send"}
      >
        <p>
          <strong>{subject}</strong> will be emailed to {checked?.recipients ?? 0} {checked?.recipients === 1 ? "person" : "people"} ({audienceInfo?.label.toLowerCase()}). This cannot be
          undone.
        </p>
        {external && <p className="mt-2 text-sm text-muted">The emails go out gradually under the server's daily limit; follow the progress on this page.</p>}
      </ConfirmDialog>
    </Card>
  );
}

function ExternalSummary({ result }: { result: BulkResult }) {
  const notes: string[] = [];
  if (result.skippedAlreadySent) notes.push(`${result.skippedAlreadySent} already received this conference's announcement`);
  if (result.skippedSuppressed) notes.push(`${result.skippedSuppressed} unsubscribed or bounced earlier`);
  const invalid = result.invalid ?? [];
  if (!notes.length && !invalid.length) return null;
  return (
    <div className="mb-2 space-y-1 text-muted">
      {notes.length > 0 && <p>Skipped: {notes.join("; ")}.</p>}
      {invalid.length > 0 && (
        <p>
          Not valid email addresses ({invalid.length}, left out): <span className="break-all">{invalid.slice(0, 20).join(", ")}{invalid.length > 20 ? ", …" : ""}</span>
        </p>
      )}
    </div>
  );
}

function AnnouncementProgress({ slug }: { slug: string }) {
  const q = useQuery(announcementQuery(slug));
  if (!q.data) return null;
  const s = q.data;
  const total = s.waiting + s.sending + s.sent + s.failed;
  return (
    <div className="rounded-lg border border-line bg-paper/60 p-3 text-sm" aria-live="polite">
      {total > 0 ? (
        <p>
          Announcements of this conference: <strong className="tabular-nums">{s.sent}</strong> sent, <span className="tabular-nums">{s.waiting + s.sending}</span> waiting
          {s.failed > 0 && (
            <>
              , <span className="tabular-nums text-danger">{s.failed}</span> not delivered
            </>
          )}
          .
        </p>
      ) : (
        <p>No announcements sent yet.</p>
      )}
      <p className="text-muted">
        {s.dailyLimit > 0
          ? `Server limit: ${s.dailyLimit} announcements a day (${s.perMinute} a minute); ${s.sentToday} handed out today (UTC).`
          : "Announcements are paused on this server (daily limit is 0)."}
      </p>
    </div>
  );
}

/* ------------------------------------------------------------------ */
/* Log                                                                 */
/* ------------------------------------------------------------------ */

const STATUS_TONE: Record<MailStatus, BadgeTone> = { queued: "neutral", sent: "success", failed: "danger" };

function StatusBadge({ item }: { item: Pick<MailLogItem, "status" | "error"> }) {
  const badge = <Badge tone={STATUS_TONE[item.status]}>{STATUS_LABELS[item.status]}</Badge>;
  if (item.status === "failed" && item.error)
    return (
      <span title={item.error} className="cursor-help">
        {badge}
        <span className="sr-only">: {item.error}</span>
      </span>
    );
  return badge;
}

function LogTab({ slug }: { slug: string }) {
  const [status, setStatus] = useState<MailStatus | "">("");
  const [templateKey, setTemplateKey] = useState("");
  const [search, setSearch] = useState("");
  const [offset, setOffset] = useState(0);
  const [openId, setOpenId] = useState<string | null>(null);
  const debouncedSearch = useDebounced(search.trim(), 350);
  const templates = useQuery(templatesQuery(slug));
  const names = useMemo(() => new Map((templates.data ?? []).map((t) => [t.key, t.name])), [templates.data]);
  const templateName = (k: string) => names.get(k) ?? (k === "bulk" ? "Bulk email" : k === "announcement" ? "Announcement" : k);

  const filter = { status, templateKey, search: debouncedSearch, offset };
  const q = useQuery(logQuery(slug, filter));
  const resetPage = <T,>(fn: (v: T) => void) => (v: T) => {
    fn(v);
    setOffset(0);
  };

  const total = q.data?.total ?? 0;
  const items = q.data?.items ?? [];

  return (
    <div className="space-y-4">
      <div className="flex flex-col gap-3 md:flex-row">
        <div className="min-w-0 flex-1">
          <SearchBox
            value={search}
            onChange={(v) => {
              setSearch(v);
              setOffset(0);
            }}
            placeholder="Search by recipient or subject"
            label="Search emails"
          />
        </div>
        <Select aria-label="Filter by status" value={status} onChange={(e) => resetPage(setStatus)(e.target.value as MailStatus | "")} className="md:w-40">
          <option value="">All statuses</option>
          <option value="queued">Queued</option>
          <option value="sent">Sent</option>
          <option value="failed">Failed</option>
        </Select>
        <Select aria-label="Filter by template" value={templateKey} onChange={(e) => resetPage(setTemplateKey)(e.target.value)} className="md:w-60">
          <option value="">All templates</option>
          <option value="bulk">Bulk email</option>
          <option value="announcement">Announcement</option>
          {(templates.data ?? []).map((t) => (
            <option key={t.key} value={t.key}>
              {t.name}
            </option>
          ))}
        </Select>
      </div>

      {q.isPending ? (
        <PageSpinner />
      ) : q.isError ? (
        <QueryError error={q.error} />
      ) : items.length === 0 ? (
        <EmptyState icon={<Inbox />} title={status || templateKey || debouncedSearch ? "No emails match" : "No emails sent yet"}>
          {status || templateKey || debouncedSearch ? "Try other filters." : "Every email the conference sends is listed here."}
        </EmptyState>
      ) : (
        <div className={cn("space-y-3", q.isPlaceholderData && "opacity-70")}>
          {/* Table (xl) */}
          <div className="hidden overflow-hidden rounded-xl border border-line bg-surface xl:block">
            <table className="w-full table-fixed text-sm">
              <colgroup>
                <col className="w-44" />
                <col className="w-32" />
                <col className="w-[24%]" />
                <col />
                <col className="w-28" />
              </colgroup>
              <thead className="border-b border-line bg-paper/60 text-left text-xs uppercase tracking-wide text-muted">
                <tr>
                  <th className="px-4 py-2.5 font-medium">Time</th>
                  <th className="px-3 py-2.5 font-medium">Template</th>
                  <th className="px-3 py-2.5 font-medium">To</th>
                  <th className="px-3 py-2.5 font-medium">Subject</th>
                  <th className="px-3 py-2.5 font-medium">Status</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-line">
                {items.map((m) => (
                  <tr key={m.id} className="cursor-pointer hover:bg-paper/60" onClick={() => setOpenId(m.id)}>
                    <td className="whitespace-nowrap px-4 py-2.5 text-muted">{formatTimestamp(m.createdAt)}</td>
                    <td className="truncate px-3 py-2.5">{templateName(m.templateKey)}</td>
                    <td className="truncate px-3 py-2.5" title={m.to.join(", ")}>
                      {recipientsText(m.to)}
                    </td>
                    <td className="px-3 py-2.5">
                      <button type="button" className="block max-w-full truncate text-left font-medium text-ink hover:text-brand" onClick={() => setOpenId(m.id)}>
                        {m.subject}
                      </button>
                    </td>
                    <td className="px-3 py-2.5">
                      <StatusBadge item={m} />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          {/* Cards */}
          <ul className="space-y-2 xl:hidden">
            {items.map((m) => (
              <li key={m.id}>
                <button type="button" onClick={() => setOpenId(m.id)} className="w-full rounded-xl border border-line bg-surface p-3 text-left hover:bg-paper/60">
                  <span className="flex items-start justify-between gap-2">
                    <span className="min-w-0 truncate font-medium">{m.subject}</span>
                    <StatusBadge item={m} />
                  </span>
                  <span className="mt-1 block truncate text-sm">{recipientsText(m.to)}</span>
                  <span className="mt-1 block text-xs text-muted">
                    {formatTimestamp(m.createdAt)} · {templateName(m.templateKey)}
                  </span>
                  {m.status === "failed" && m.error && <span className="mt-1 block text-xs text-danger">{m.error}</span>}
                </button>
              </li>
            ))}
          </ul>
          <div className="flex flex-wrap items-center justify-between gap-3 text-sm">
            <span className="text-muted" aria-live="polite">
              {offset + 1}–{offset + items.length} of {total}
            </span>
            <div className="flex gap-2">
              <Button variant="secondary" className="h-9" disabled={offset === 0} onClick={() => setOffset(Math.max(0, offset - PAGE_SIZE))}>
                <ChevronLeft className="size-4" aria-hidden />
                Previous
              </Button>
              <Button variant="secondary" className="h-9" disabled={offset + PAGE_SIZE >= total} onClick={() => setOffset(offset + PAGE_SIZE)}>
                Next
                <ChevronRight className="size-4" aria-hidden />
              </Button>
            </div>
          </div>
        </div>
      )}
      <EmailDetailDialog slug={slug} emailId={openId} onClose={() => setOpenId(null)} templateName={templateName} />
    </div>
  );
}

function recipientsText(to: string[]) {
  if (to.length === 0) return "—";
  return to.length === 1 ? to[0] : `${to[0]} +${to.length - 1}`;
}

function EmailDetailDialog({ slug, emailId, onClose, templateName }: { slug: string; emailId: string | null; onClose: () => void; templateName: (k: string) => string }) {
  const q = useQuery({ ...detailQuery(slug, emailId ?? ""), enabled: !!emailId });
  const d = q.data;
  return (
    <Dialog open={!!emailId} onClose={onClose} title="Email" className="max-w-2xl">
      {q.isPending ? (
        <PageSpinner />
      ) : q.isError ? (
        <QueryError error={q.error} notFound="This email no longer exists." />
      ) : d ? (
        <div className="space-y-3">
          <dl className="grid grid-cols-[6rem_minmax(0,1fr)] gap-x-3 gap-y-1 text-sm">
            <dt className="text-muted">Status</dt>
            <dd>
              <StatusBadge item={d} />
            </dd>
            <dt className="text-muted">Template</dt>
            <dd>{templateName(d.templateKey)}</dd>
            <dt className="text-muted">To</dt>
            <dd className="break-words">{d.to.join(", ") || "—"}</dd>
            {d.cc.length > 0 && (
              <>
                <dt className="text-muted">Cc</dt>
                <dd className="break-words">{d.cc.join(", ")}</dd>
              </>
            )}
            <dt className="text-muted">Created</dt>
            <dd>{formatTimestamp(d.createdAt)}</dd>
            <dt className="text-muted">Sent</dt>
            <dd>{d.sentAt ? formatTimestamp(d.sentAt) : "—"}</dd>
            {d.attachmentCount > 0 && (
              <>
                <dt className="text-muted">Attachments</dt>
                <dd className="inline-flex items-center gap-1">
                  <Paperclip className="size-3.5" aria-hidden />
                  {d.attachmentCount}
                </dd>
              </>
            )}
          </dl>
          {d.status === "failed" && d.error && <Alert kind="error">{d.error}</Alert>}
          <EmailCard subject={d.subject} body={d.body} />
        </div>
      ) : null}
    </Dialog>
  );
}

import { keepPreviousData, queryOptions } from "@tanstack/react-query";
import { ApiError, call, client, type Schemas } from "@/lib/api";

export type MailTemplate = Schemas["MailTemplate"];
export type MailTemplateInput = Schemas["MailTemplateInput"];
export type MailAudience = Schemas["MailAudience"];
export type MailLogItem = Schemas["MailLogItem"];
export type MailLogDetail = Schemas["MailLogDetail"];
export type MailStatus = MailLogItem["status"];

export const PAGE_SIZE = 50;

/** Query keys (all under ["conference", slug, "emails"]). */
export const mailKeys = {
  all: (slug: string) => ["conference", slug, "emails"] as const,
  templates: (slug: string) => ["conference", slug, "emails", "templates"] as const,
  preview: (slug: string, key: string, body: MailTemplateInput) => ["conference", slug, "emails", "preview", key, body] as const,
  log: (slug: string, f: LogFilter) => ["conference", slug, "emails", "log", f] as const,
  detail: (slug: string, id: string) => ["conference", slug, "emails", "detail", id] as const,
};

export interface LogFilter {
  status: MailStatus | "";
  templateKey: string;
  search: string;
  offset: number;
}

export const templatesQuery = (slug: string) =>
  queryOptions({
    queryKey: mailKeys.templates(slug),
    queryFn: () => call(client.GET("/api/conferences/{slug}/email-templates", { params: { path: { slug } } })),
  });

export const previewQuery = (slug: string, key: string, body: MailTemplateInput) =>
  queryOptions({
    queryKey: mailKeys.preview(slug, key, body),
    queryFn: () => call(client.POST("/api/conferences/{slug}/email-templates/{key}/preview", { params: { path: { slug, key } }, body })),
    placeholderData: keepPreviousData,
    retry: false,
    staleTime: Infinity,
  });

export const logQuery = (slug: string, f: LogFilter) =>
  queryOptions({
    queryKey: mailKeys.log(slug, f),
    queryFn: () =>
      call(
        client.GET("/api/conferences/{slug}/emails", {
          params: {
            path: { slug },
            query: {
              limit: PAGE_SIZE,
              offset: f.offset,
              ...(f.status ? { status: f.status } : {}),
              ...(f.templateKey ? { templateKey: f.templateKey } : {}),
              ...(f.search ? { search: f.search } : {}),
            },
          },
        }),
      ),
    placeholderData: keepPreviousData,
  });

export const detailQuery = (slug: string, emailId: string) =>
  queryOptions({
    queryKey: mailKeys.detail(slug, emailId),
    queryFn: () => call(client.GET("/api/conferences/{slug}/emails/{emailId}", { params: { path: { slug, emailId } } })),
  });

export const AUDIENCES: { value: MailAudience; label: string; hint: string }[] = [
  { value: "all_authors", label: "All authors", hint: "Submitters and all listed authors of every non-withdrawn submission." },
  { value: "accepted_authors", label: "Authors of accepted papers", hint: "Submitters and all listed authors of accepted papers." },
  { value: "rejected_authors", label: "Authors of rejected papers", hint: "Submitters and all listed authors of rejected papers." },
  { value: "undecided_authors", label: "Authors awaiting a decision", hint: "Submitters and all listed authors of papers without a decision yet." },
  { value: "presenters", label: "Presenting authors", hint: "Authors marked as presenting an accepted paper." },
  { value: "presented_authors", label: "Authors of presented papers", hint: "Submitters and all listed authors of papers marked as presented." },
  { value: "camera_ready_missing", label: "Presented, camera-ready missing", hint: "Submitters and all listed authors of presented papers that have not uploaded a camera-ready version yet (for reminders)." },
  { value: "pc_members", label: "Program committee", hint: "Every member of the program committee." },
  { value: "pending_reviewers", label: "Reviewers with pending reviews", hint: "PC members who still have unsubmitted reviews." },
  {
    value: "external_list",
    label: "External mailing list (announcement)",
    hint: "Paste a list of addresses, e.g. to announce the call for papers. Sent slowly under the server's daily limit, with an unsubscribe link.",
  },
];

export interface ExternalRecipient {
  email: string;
  name?: string;
}

/** Parses pasted CSV / spreadsheet rows: "email,name", "name,email", "email;name", tab-separated, or a
 * bare address per line. A header row and blank lines are ignored. */
export function parseRecipients(text: string): ExternalRecipient[] {
  const out: ExternalRecipient[] = [];
  for (const raw of text.split(/\r?\n/)) {
    const line = raw.trim();
    if (!line) continue;
    const cells = splitRow(line);
    const i = cells.findIndex((c) => c.includes("@"));
    if (i < 0) continue; // header or junk
    const email = cells[i];
    const name = cells.filter((_, j) => j !== i).join(" ").replace(/\s+/g, " ").trim();
    out.push(name ? { email, name } : { email });
  }
  return out;
}

function splitRow(line: string): string[] {
  const sep = line.includes("\t") ? "\t" : line.includes(";") && !line.includes(",") ? ";" : ",";
  const cells: string[] = [];
  let cur = "";
  let quoted = false;
  for (let k = 0; k < line.length; k++) {
    const ch = line[k];
    if (ch === '"') {
      if (quoted && line[k + 1] === '"') {
        cur += '"';
        k++;
      } else quoted = !quoted;
    } else if (ch === sep && !quoted) {
      cells.push(cur.trim());
      cur = "";
    } else cur += ch;
  }
  cells.push(cur.trim());
  return cells;
}

export const announcementQuery = (slug: string) =>
  queryOptions({
    queryKey: [...mailKeys.all(slug), "announcements"],
    queryFn: () => call(client.GET("/api/conferences/{slug}/emails/announcements", { params: { path: { slug } } })),
    refetchInterval: 30_000,
  });

export const BULK_PLACEHOLDERS = [
  { token: "{{.Name}}", description: "Recipient's full name" },
  { token: "{{.ConferenceName}}", description: "Conference name" },
  { token: "{{.Acronym}}", description: "Conference acronym" },
  { token: "{{.ConferenceURL}}", description: "Link to the conference page" },
];

/** External lists also get the unsubscribe link (a standard footer is added when it is not used). */
export const ANNOUNCEMENT_PLACEHOLDERS = [
  ...BULK_PLACEHOLDERS,
  { token: "{{.UnsubscribeURL}}", description: "Unsubscribe link (optional; otherwise an English footer is added)" },
];

export const STATUS_LABELS: Record<MailStatus, string> = { queued: "Queued", sent: "Sent", failed: "Failed" };

export function errorText(e: unknown): string {
  if (e instanceof ApiError) return e.message;
  return "Network error. Please try again.";
}

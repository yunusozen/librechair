import type { ReactNode } from "react";
import { useParams } from "@tanstack/react-router";
import { queryOptions, useQuery } from "@tanstack/react-query";
import { BadgeCheck, Download, FileQuestion, ShieldAlert } from "lucide-react";
import { ApiError, call, client, type Schemas } from "@/lib/api";
import { formatInstant } from "@/lib/dates";
import { cn } from "@/lib/cn";
import { Alert } from "@/components/ui/alert";
import { Card } from "@/components/ui/card";
import { buttonClass } from "@/components/ui/link-button";
import { PageSpinner } from "@/components/ui/spinner";

type DocVerification = Schemas["DocVerification"];

const KIND_LABELS: Record<Schemas["DocKind"], string> = {
  acceptance_letter: "Acceptance letter",
  certificate: "Certificate of presentation",
  committee_certificate: "Certificate of appreciation",
  conference_statement: "Conference statement",
};

export const documentVerificationQuery = (token: string) =>
  queryOptions({
    queryKey: ["public", "document", token] as const,
    queryFn: () => call(client.GET("/api/public/documents/{token}", { params: { path: { token } } })),
    retry: false,
    enabled: token !== "",
  });

/** /verify/$token — public (no sign-in) verification of an issued acceptance letter or certificate. */
export function VerifyDocumentPage() {
  const params = useParams({ strict: false }) as Record<string, string | undefined>;
  const token = params.token ?? "";
  const q = useQuery(documentVerificationQuery(token));

  if (!token) return <Shell><NotFound /></Shell>;
  if (q.isPending) return <PageSpinner />;
  if (q.isError) {
    const notFound = q.error instanceof ApiError && (q.error.status === 404 || q.error.status === 400);
    return (
      <Shell>
        {notFound ? <NotFound /> : <Alert kind="error">Could not check this document right now. Please try again later.</Alert>}
      </Shell>
    );
  }
  return (
    <Shell>
      <Verification v={q.data} />
    </Shell>
  );
}

function Shell({ children }: { children: ReactNode }) {
  return <div className="mx-auto max-w-2xl print:max-w-none">{children}</div>;
}

function NotFound() {
  return (
    <Card className="px-6 py-10 text-center">
      <FileQuestion className="mx-auto size-10 text-muted" aria-hidden />
      <h1 className="mt-3 text-2xl font-semibold">No document matches this link</h1>
      <p className="mx-auto mt-2 max-w-md text-sm text-muted">
        Check that the address was copied completely, including every character after <span className="font-mono">/verify/</span>. If you scanned a QR code
        from a printed document, try scanning it again.
      </p>
    </Card>
  );
}

function Verification({ v }: { v: DocVerification }) {
  const revoked = v.revoked || !v.valid;
  const kind = KIND_LABELS[v.kind] ?? "Document";
  return (
    <Card className={cn("overflow-hidden print:shadow-none", revoked ? "border-danger/30" : "border-success/30")}>
      <header className={cn("flex flex-col items-center gap-2 px-6 py-8 text-center", revoked ? "bg-danger-soft" : "bg-success-soft")}>
        <span
          className={cn(
            "grid size-16 place-items-center rounded-full border-4 bg-surface",
            revoked ? "border-danger/40 text-danger" : "border-success/40 text-success",
          )}
          aria-hidden
        >
          {revoked ? <ShieldAlert className="size-8" /> : <BadgeCheck className="size-8" />}
        </span>
        <h1 className={cn("text-2xl font-semibold", revoked ? "text-danger" : "text-success")}>
          {revoked ? "This document has been revoked" : "Verified document"}
        </h1>
        <p className="max-w-md text-sm text-ink/80">
          {revoked
            ? `The organisers of ${v.conferenceAcronym || v.conferenceName} have withdrawn this ${kind.toLowerCase()}. It is no longer valid.`
            : `This ${kind.toLowerCase()} was issued by ${v.conferenceAcronym || v.conferenceName} through LibreChair and has not been altered or revoked.`}
        </p>
      </header>

      <dl className="divide-y divide-line px-6 text-sm">
        <Row label="Document">{kind}</Row>
        {v.kind !== "conference_statement" && (
          <Row label="Issued to">
            <span className="text-base font-semibold">{v.recipientName}</span>
          </Row>
        )}
        {v.kind === "conference_statement" ? null : v.role ? (
          <Row label="Role">
            <span className="font-medium">{v.role}</span>
          </Row>
        ) : (
          <Row label="Paper">
            <span className="font-medium">{v.paperTitle}</span>
            <span className="block text-muted">Submission #{v.paperNumber}</span>
          </Row>
        )}
        <Row label="Conference">
          <span className="font-medium">{v.conferenceName}</span>
          {v.conferenceAcronym && <span className="text-muted"> ({v.conferenceAcronym})</span>}
          {(v.conferenceDates || v.conferenceLocation) && (
            <span className="block text-muted">{[v.conferenceDates, v.conferenceLocation].filter(Boolean).join(" · ")}</span>
          )}
        </Row>
        <Row label="Issued on">{formatInstant(v.issuedAt, Intl.DateTimeFormat().resolvedOptions().timeZone)}</Row>
      </dl>

      {!revoked && v.pdfUrl && (
        <div className="border-t border-line px-6 py-5 print:hidden">
          <a href={v.pdfUrl} target="_blank" rel="noopener noreferrer" className={buttonClass("primary", "w-full sm:w-auto")}>
            <Download className="size-4" aria-hidden /> Download PDF
          </a>
        </div>
      )}
    </Card>
  );
}

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid gap-1 py-3 sm:grid-cols-[9rem_1fr] sm:gap-4">
      <dt className="text-muted">{label}</dt>
      <dd className="min-w-0 break-words">{children}</dd>
    </div>
  );
}

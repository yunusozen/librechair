import { useState, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { Award, Check, Clock, Copy, Download, FileCheck2, Info, MessageSquareText, Mic, PartyPopper, Upload } from "lucide-react";
import { formatInstant } from "@/lib/dates";
import { cn } from "@/lib/cn";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { buttonClass } from "@/components/ui/link-button";
import { PlainText } from "@/features/conference/components";
import { CONFIDENCE_LABELS, CRITERIA, RATING_LABELS, ScoreBadge } from "@/features/review/scores";
import {
  reviewsForAuthorsQuery,
  submissionDocumentsQuery,
  type DocIssued,
  type DocKind,
  type RevAuthorReview,
  type SubDetail,
} from "./api";

function Section({ title, icon, children }: { title: string; icon?: ReactNode; children: ReactNode }) {
  return (
    <section>
      <h2 className="mb-3 flex items-center gap-2 text-xl font-semibold">
        {icon}
        {title}
      </h2>
      {children}
    </section>
  );
}

// ---------------------------------------------------------------------------
// Decision

/**
 * Prominent decision card. Rendered for accepted/rejected submissions. Authors only see these
 * statuses once notified; chairs may see a recorded but not yet notified decision.
 */
export function DecisionPanel({ d, onUploadCameraReady }: { d: SubDetail; onUploadCameraReady?: () => void }) {
  if (d.status !== "accepted" && d.status !== "rejected") return null;
  const accepted = d.status === "accepted";
  const hasCameraReady = d.files.some((f) => f.kind === "camera_ready");

  return (
    <section aria-labelledby="decision-heading">
      <Card className={cn("overflow-hidden border-l-4", accepted ? "border-l-success" : "border-l-muted")}>
        <div className={cn("flex items-start gap-3 px-5 py-4 sm:px-6", accepted ? "bg-success-soft" : "bg-paper")}>
          <span
            className={cn("grid size-10 shrink-0 place-items-center rounded-full", accepted ? "bg-success text-white" : "bg-line text-muted")}
            aria-hidden
          >
            {accepted ? <PartyPopper className="size-5" /> : <Info className="size-5" />}
          </span>
          <div className="min-w-0 flex-1">
            <h2 id="decision-heading" className={cn("text-xl font-semibold", accepted ? "text-success" : "text-ink")}>
              {accepted ? "Congratulations, your paper was accepted" : "Not accepted"}
            </h2>
            <p className="mt-0.5 text-sm text-muted">
              {d.decisionNotifiedAt
                ? `Decision notified ${formatInstant(d.decisionNotifiedAt, d.timezone)}`
                : d.viewerIsChair
                  ? "Decision recorded; the authors have not been notified yet."
                  : null}
            </p>
          </div>
          {d.presented && (
            <Badge tone="accent" className="mt-1 shrink-0">
              <Mic className="mr-1 size-3" aria-hidden /> Marked as presented
            </Badge>
          )}
        </div>

        <div className="space-y-4 px-5 py-4 sm:px-6">
          {d.decisionNote.trim() ? (
            <div>
              <h3 className="mb-1 text-sm font-semibold text-muted">Message from the chairs</h3>
              <PlainText text={d.decisionNote} className="text-[15px] leading-relaxed" />
            </div>
          ) : (
            !accepted && (
              <p className="text-sm text-muted">
                Thank you for submitting to {d.conferenceAcronym}. We hope the reviews below are helpful for your future work.
              </p>
            )
          )}

          {accepted && (
            <div className="rounded-md border border-line bg-paper px-4 py-3 text-sm">
              <h3 className="flex items-center gap-1.5 font-semibold">
                <FileCheck2 className="size-4 text-brand" aria-hidden /> Camera-ready version
              </h3>
              <p className="mt-1 text-muted">
                Please address the reviewers' comments and upload the final PDF of your paper as the camera-ready version.
                {d.blindReview === "double" && " Add back the author names and affiliations that were removed for blind review."}
              </p>
              {d.cameraReadyDeadline && (
                <p className="mt-2 flex items-start gap-1.5">
                  <Clock className="mt-0.5 size-4 shrink-0 text-muted" aria-hidden />
                  <span>
                    Deadline: <strong>{formatInstant(d.cameraReadyDeadline, d.timezone)}</strong>
                  </span>
                </p>
              )}
              {hasCameraReady && (
                <p className="mt-2 flex items-center gap-1.5 text-success">
                  <Check className="size-4" aria-hidden /> A camera-ready version has been uploaded.
                </p>
              )}
              {d.permissions.canUploadCameraReady && onUploadCameraReady && (
                <Button className="mt-3" onClick={onUploadCameraReady}>
                  <Upload className="size-4" aria-hidden /> {hasCameraReady ? "Upload a new camera-ready version" : "Upload camera-ready version"}
                </Button>
              )}
              {!d.permissions.canUploadCameraReady && !hasCameraReady && (
                <p className="mt-2 text-muted">
                  {d.permissions.cameraReadyNeedsPresentation && !d.presented
                    ? "The camera-ready version can only be uploaded after your paper has been presented at the conference. Papers that were not presented cannot proceed to this stage."
                    : "Camera-ready uploads are not open at the moment."}
                </p>
              )}
            </div>
          )}
        </div>
      </Card>
    </section>
  );
}

// ---------------------------------------------------------------------------
// Reviews

/** Reviews released to the authors. Renders nothing while loading, on error or when empty. */
export function AuthorReviewsSection({ d }: { d: SubDetail }) {
  const q = useQuery(reviewsForAuthorsQuery(d.id));
  if (!q.data?.length) return null;
  return (
    <Section title="Reviews" icon={<MessageSquareText className="size-5 text-muted" aria-hidden />}>
      {d.viewerIsChair && !d.viewerIsAuthor && <p className="-mt-1 mb-3 text-sm text-muted">As the authors see them (without confidential comments).</p>}
      <div className="space-y-4">
        {q.data.map((r, i) => (
          <AuthorReviewCard key={r.reviewerLabel + i} r={r} />
        ))}
      </div>
    </Section>
  );
}

function AuthorReviewCard({ r }: { r: RevAuthorReview }) {
  const texts = [
    { label: "Summary", text: r.summary },
    { label: "Strengths", text: r.strengths },
    { label: "Weaknesses", text: r.weaknesses },
    { label: "Comments to the authors", text: r.commentsToAuthors },
  ].filter((t) => t.text.trim());
  const criteria = CRITERIA.filter((c) => r[c.key] != null);
  return (
    <Card>
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line px-4 py-3 sm:px-5">
        <h3 className="font-semibold">{r.reviewerLabel}</h3>
        {r.overallScore != null && <ScoreBadge score={r.overallScore} />}
      </div>
      <div className="space-y-4 px-4 py-4 text-sm sm:px-5">
        {(r.confidence != null || criteria.length > 0) && (
          <dl className="flex flex-wrap gap-x-6 gap-y-2">
            {r.confidence != null && (
              <div className="flex items-center gap-2">
                <dt className="text-muted">Confidence</dt>
                <dd className="font-medium">
                  {r.confidence} – {CONFIDENCE_LABELS[r.confidence]}
                </dd>
              </div>
            )}
            {criteria.map((c) => (
              <div key={c.key} className="flex items-center gap-2">
                <dt className="text-muted">{c.label}</dt>
                <dd className="font-medium">
                  {r[c.key]} – {RATING_LABELS[r[c.key] as number]}
                </dd>
              </div>
            ))}
          </dl>
        )}
        {texts.map((t) => (
          <div key={t.label}>
            <h4 className="mb-1 font-semibold">{t.label}</h4>
            <PlainText text={t.text} className="leading-relaxed" />
          </div>
        ))}
        {!texts.length && <p className="text-muted">No written comments.</p>}
      </div>
    </Card>
  );
}

// ---------------------------------------------------------------------------
// Documents

export const DOC_KIND_LABELS: Record<DocKind, string> = {
  acceptance_letter: "Acceptance letter",
  certificate: "Certificate of presentation",
  committee_certificate: "Certificate of appreciation",
  conference_statement: "Conference statement",
};

/** Issued acceptance letters and certificates. Renders nothing while loading, on error or when empty. */
export function DocumentsSection({ d }: { d: SubDetail }) {
  const q = useQuery(submissionDocumentsQuery(d.id));
  const docs = (q.data ?? []).filter((x) => !x.revoked);
  if (!docs.length) return null;
  return (
    <Section title="Documents" icon={<Award className="size-5 text-muted" aria-hidden />}>
      <Card className="divide-y divide-line">
        {docs.map((doc) => (
          <DocumentRow key={doc.id} doc={doc} timeZone={d.timezone} />
        ))}
      </Card>
    </Section>
  );
}

function DocumentRow({ doc, timeZone }: { doc: DocIssued; timeZone: string }) {
  return (
    <div className="flex flex-col gap-3 px-4 py-3 sm:flex-row sm:items-center sm:px-5">
      <div className="flex min-w-0 flex-1 gap-3">
        <Award className="mt-0.5 size-5 shrink-0 text-accent" aria-hidden />
        <div className="min-w-0">
          <p className="font-medium">{DOC_KIND_LABELS[doc.kind]}</p>
          <p className="text-sm text-muted">
            {doc.recipientName} · issued {formatInstant(doc.issuedAt, timeZone)}
          </p>
        </div>
      </div>
      <div className="flex flex-wrap gap-2 pl-8 sm:pl-0">
        <a href={doc.publicUrl} target="_blank" rel="noopener noreferrer" className={buttonClass("secondary", "h-9 px-3")}>
          <Download className="size-4" aria-hidden /> Download PDF
        </a>
        <CopyButton text={doc.verifyUrl} label="Verification link" />
      </div>
    </div>
  );
}

function CopyButton({ text, label }: { text: string; label: string }) {
  const [state, setState] = useState<"idle" | "copied" | "failed">("idle");
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text);
      setState("copied");
    } catch {
      setState("failed");
      window.prompt("Copy this link:", text);
    }
    window.setTimeout(() => setState("idle"), 2000);
  };
  return (
    <button type="button" onClick={copy} className={buttonClass("ghost", "h-9 px-3 text-brand")} title={text} aria-live="polite">
      {state === "copied" ? <Check className="size-4" aria-hidden /> : <Copy className="size-4" aria-hidden />}
      {state === "copied" ? "Copied" : label}
    </button>
  );
}

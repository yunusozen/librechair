import { EyeOff } from "lucide-react";
import { formatInstant } from "@/lib/dates";
import { PlainText } from "@/features/conference/components";
import type { RevReview } from "./api";
import { CONFIDENCE_LABELS, CRITERIA, RATING_LABELS, ScoreBadge } from "./scores";

/** Read-only rendering of a review (own read-only review, or another reviewer's). */
export function ReviewDisplay({ review, timeZone, showConfidential }: { review: RevReview; timeZone: string; showConfidential?: boolean }) {
  const texts = [
    { label: "Summary", text: review.summary },
    { label: "Strengths", text: review.strengths },
    { label: "Weaknesses", text: review.weaknesses },
    { label: "Comments to the authors", text: review.commentsToAuthors },
  ].filter((t) => t.text.trim());
  const criteria = CRITERIA.filter((c) => review[c.key] != null);
  return (
    <div className="space-y-4 text-sm">
      <dl className="flex flex-wrap gap-x-6 gap-y-2">
        <div className="flex items-center gap-2">
          <dt className="text-muted">Overall</dt>
          <dd>
            <ScoreBadge score={review.overallScore} />
          </dd>
        </div>
        <div className="flex items-center gap-2">
          <dt className="text-muted">Confidence</dt>
          <dd className="font-medium">{review.confidence != null ? `${review.confidence} – ${CONFIDENCE_LABELS[review.confidence]}` : "—"}</dd>
        </div>
        {criteria.map((c) => (
          <div key={c.key} className="flex items-center gap-2">
            <dt className="text-muted">{c.label}</dt>
            <dd className="font-medium">
              {review[c.key]} – {RATING_LABELS[review[c.key] as number]}
            </dd>
          </div>
        ))}
      </dl>
      {texts.map((t) => (
        <div key={t.label}>
          <h4 className="mb-1 font-semibold">{t.label}</h4>
          <PlainText text={t.text} className="leading-relaxed" />
        </div>
      ))}
      {showConfidential && review.confidentialComments.trim() && (
        <div className="rounded-md border border-accent/40 bg-accent/5 px-3 py-2.5">
          <h4 className="mb-1 flex items-center gap-1.5 font-semibold text-[#8a6320]">
            <EyeOff className="size-4" aria-hidden /> Confidential comments (not shown to authors)
          </h4>
          <PlainText text={review.confidentialComments} className="leading-relaxed" />
        </div>
      )}
      <p className="text-xs text-muted">
        {review.status === "submitted" && review.submittedAt ? `Submitted ${formatInstant(review.submittedAt, timeZone)}` : "Draft"}
        {" · last updated "}
        {formatInstant(review.updatedAt, timeZone)}
      </p>
    </div>
  );
}

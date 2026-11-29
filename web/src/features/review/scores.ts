import { createElement } from "react";
import { Badge, type BadgeTone } from "@/components/ui/badge";

/** Overall evaluation, -3..+3. */
export const OVERALL_LABELS: Record<number, string> = {
  3: "Strong accept",
  2: "Accept",
  1: "Weak accept",
  0: "Borderline",
  [-1]: "Weak reject",
  [-2]: "Reject",
  [-3]: "Strong reject",
};
export const OVERALL_VALUES = [-3, -2, -1, 0, 1, 2, 3] as const;

/** Reviewer confidence, 1..5. */
export const CONFIDENCE_LABELS: Record<number, string> = {
  1: "None",
  2: "Low",
  3: "Medium",
  4: "High",
  5: "Expert",
};

/** Generic 1..5 rating (originality, technical quality, clarity, relevance). */
export const RATING_LABELS: Record<number, string> = {
  1: "Poor",
  2: "Fair",
  3: "Good",
  4: "Very good",
  5: "Excellent",
};
export const FIVE_VALUES = [1, 2, 3, 4, 5] as const;

/** The optional 1..5 criteria, in display order. */
export const CRITERIA = [
  { key: "originality", label: "Originality" },
  { key: "technicalQuality", label: "Technical quality" },
  { key: "clarity", label: "Clarity" },
  { key: "relevance", label: "Relevance" },
] as const;

export type CriterionKey = (typeof CRITERIA)[number]["key"];

/** "+2" / "0" / "-1". */
export function formatOverall(score: number): string {
  return score > 0 ? `+${score}` : String(score);
}

export function overallLabel(score: number | null | undefined): string {
  return score == null ? "—" : `${formatOverall(score)} ${OVERALL_LABELS[score] ?? ""}`.trim();
}

export function overallTone(score: number | null | undefined): BadgeTone {
  if (score == null) return "neutral";
  if (score >= 2) return "success";
  if (score > 0) return "brand";
  if (score === 0) return "accent";
  return "danger";
}

/** Badge for an overall score, e.g. "+2 Accept" in green. */
export function ScoreBadge({ score, className }: { score: number | null | undefined; className?: string }) {
  return createElement(Badge, { tone: overallTone(score), className, children: overallLabel(score) });
}

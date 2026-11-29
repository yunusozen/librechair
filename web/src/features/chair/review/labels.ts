import type { RevAssignmentStatus, RevPreference, RevReview } from "./api";

export const OVERALL_LABELS: Record<number, string> = {
  [-3]: "Strong reject",
  [-2]: "Reject",
  [-1]: "Weak reject",
  0: "Borderline",
  1: "Weak accept",
  2: "Accept",
  3: "Strong accept",
};

export const CONFIDENCE_LABELS: Record<number, string> = {
  1: "None",
  2: "Low",
  3: "Medium",
  4: "High",
  5: "Expert",
};

/** Generic 1..5 rating labels for the secondary criteria. */
export const RATING_LABELS: Record<number, string> = {
  1: "Poor",
  2: "Fair",
  3: "Good",
  4: "Very good",
  5: "Excellent",
};

export const CRITERIA: { key: keyof RevReview; label: string; labels: Record<number, string> }[] = [
  { key: "overallScore", label: "Overall", labels: OVERALL_LABELS },
  { key: "confidence", label: "Confidence", labels: CONFIDENCE_LABELS },
  { key: "originality", label: "Originality", labels: RATING_LABELS },
  { key: "technicalQuality", label: "Technical quality", labels: RATING_LABELS },
  { key: "clarity", label: "Clarity", labels: RATING_LABELS },
  { key: "relevance", label: "Relevance", labels: RATING_LABELS },
];

export function signed(n: number): string {
  return n > 0 ? `+${n}` : String(n);
}

export function overallText(n: number | null | undefined): string {
  if (n === null || n === undefined) return "—";
  return `${signed(n)} ${OVERALL_LABELS[n] ?? ""}`.trim();
}

/** Averages: one decimal with sign. */
export function formatScore(n: number | null | undefined): string {
  if (n === null || n === undefined) return "—";
  const r = Math.round(n * 10) / 10;
  return r > 0 ? `+${r.toFixed(1)}` : r.toFixed(1);
}

export const CONTROVERSIAL_SPREAD = 3;

export const ASSIGNMENT_STATUS_LABELS: Record<RevAssignmentStatus, string> = {
  pending: "Pending",
  accepted: "Accepted",
  completed: "Completed",
  declined: "Declined",
};

export const PREFERENCE_LABELS: Record<RevPreference, string> = {
  eager: "Eager",
  willing: "Willing",
  pinch: "In a pinch",
  no: "Not willing",
};

/** Small text icon per bid preference (usable inside <option>). */
export const PREFERENCE_ICONS: Record<RevPreference, string> = {
  eager: "★",
  willing: "✓",
  pinch: "~",
  no: "✕",
};

export const CONFLICT_SOURCE_LABELS: Record<string, string> = {
  author: "Declared by author",
  reviewer: "Declared by reviewer",
  chair: "Set by chair",
  auto: "Automatic",
};

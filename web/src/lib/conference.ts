import type { Schemas } from "./api";

export type ConfStatus = Schemas["ConfStatus"];
export type ConfRole = Schemas["ConfRole"];

export const STATUS_LABELS: Record<ConfStatus, string> = {
  draft: "Draft",
  open: "Open for submissions",
  review: "Reviewing",
  decisions: "Decisions",
  camera_ready: "Camera-ready",
  finished: "Finished",
  archived: "Archived",
};

/** The phase sequence a conference moves through (archived sits outside it). */
export const PHASES: ConfStatus[] = ["draft", "open", "review", "decisions", "camera_ready", "finished"];

export const ROLE_LABELS: Record<ConfRole, string> = { chair: "Chair", pc: "PC member" };

/** Settings (as loaded) -> the full input body expected by PUT settings. */
export function settingsToInput(s: Schemas["ConfSettings"]): Schemas["ConfSettingsInput"] {
  return {
    name: s.name,
    acronym: s.acronym,
    description: s.description,
    website: s.website,
    location: s.location,
    contactEmail: s.contactEmail,
    organizerInstitution: s.organizerInstitution,
    startDate: s.startDate ?? null,
    endDate: s.endDate ?? null,
    submissionDeadline: s.submissionDeadline ?? null,
    reviewDeadline: s.reviewDeadline ?? null,
    notificationDate: s.notificationDate ?? null,
    cameraReadyDeadline: s.cameraReadyDeadline ?? null,
    timezone: s.timezone,
    status: s.status,
    blindReview: s.blindReview,
    reviewersPerPaper: s.reviewersPerPaper,
    maxUploadMb: s.maxUploadMb,
    allowSupplementary: s.allowSupplementary,
    authorsSeeReviews: s.authorsSeeReviews,
    pcSeeOtherReviews: s.pcSeeOtherReviews,
    biddingOpen: s.biddingOpen,
    reminderDaysBefore: s.reminderDaysBefore,
    certificateRecipients: s.certificateRecipients,
    aiEnabled: s.aiEnabled,
    aiInstructions: s.aiInstructions,
  };
}

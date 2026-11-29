import type { RevWorkspace } from "./api";

/**
 * Placeholder for the AI assistant panel (next phase): AI-generated summary and draft review.
 * It is rendered inside <ReviewFormBridge>, so the real panel can call
 * `useReviewFormApi()?.applyDraftToForm(partial)` to prefill the review form.
 */
export function AiAssistSlot(_props: { ws: RevWorkspace }) {
  return null;
}

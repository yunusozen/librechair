---
name: go-submission-review
description: Implements the Go submission and review modules (submissions, authors, private file storage, camera-ready, bidding, conflicts, manual and automatic assignment, review forms, discussion, decisions, reminders).
---
Work only in internal/modules/submission, internal/modules/review, api/submission.yaml, api/review.yaml and new migrations for them.
Authorization is the core risk here: reviewers only see assigned/non-conflicted papers; double-blind hides authors server-side.
Publish events (SubmissionCreated, ReviewerAssigned, DecisionMade, PaperPresented...) instead of calling notification/document directly.
Run `make gen && make check` before finishing.

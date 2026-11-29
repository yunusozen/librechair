import { Link } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { ArrowLeft, Download, FileText, Lock } from "lucide-react";
import { formatInstant } from "@/lib/dates";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Card } from "@/components/ui/card";
import { PageSpinner } from "@/components/ui/spinner";
import { PlainText, QueryError } from "@/features/conference/components";
import { formatBytes } from "@/features/submission/components";
import { revPaths, workspaceQuery, type RevFile, type RevWorkspace } from "./api";
import { AiAssistSlot } from "./AiAssistSlot";
import { AssignmentStatusBadge, DueLine, RespondButtons, Section, useRouteParam } from "./components";
import { Discussion } from "./Discussion";
import { ReviewDisplay } from "./ReviewDisplay";
import { ReviewForm, ReviewFormBridge } from "./ReviewForm";

const FILE_LABELS: Record<RevFile["kind"], string> = { paper: "Paper", supplementary: "Supplementary material", camera_ready: "Camera-ready" };

/** /reviews/$assignmentId */
export function ReviewWorkspacePage() {
  const id = useRouteParam("assignmentId");
  const q = useQuery(workspaceQuery(id));
  if (q.isPending) return <PageSpinner />;
  if (q.isError)
    return (
      <div className="mx-auto max-w-3xl">
        <QueryError error={q.error} notFound="This review assignment does not exist or is not yours." />
      </div>
    );
  return <Workspace key={id} ws={q.data} />;
}

function Workspace({ ws }: { ws: RevWorkspace }) {
  const a = ws.assignment;
  return (
    <ReviewFormBridge>
      <div className="mx-auto max-w-7xl space-y-6">
        <Link to={revPaths.home(ws.conferenceSlug)} className="inline-flex items-center gap-1 text-sm text-muted hover:text-ink">
          <ArrowLeft className="size-4" aria-hidden /> {ws.conferenceAcronym} reviewer area
        </Link>

        {a.status === "pending" && (
          <div className="flex flex-col gap-3 rounded-lg border border-accent/40 bg-accent/10 px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
            <div className="text-sm">
              <p className="font-semibold">You have been asked to review this paper.</p>
              <p className="text-muted">Please accept or decline. Saving a review also accepts the assignment.</p>
            </div>
            <RespondButtons assignment={a} />
          </div>
        )}

        <div className="grid gap-8 lg:grid-cols-[minmax(0,5fr)_minmax(0,7fr)] lg:items-start">
          <aside className="min-w-0 lg:sticky lg:top-6 lg:max-h-[calc(100vh-3rem)] lg:overflow-y-auto lg:pr-2" aria-label="Paper">
            <PaperPanel ws={ws} />
          </aside>
          <div className="min-w-0 space-y-8">
            <AiAssistSlot ws={ws} />
            <ReviewForm ws={ws} />
            {ws.otherReviews.length > 0 && (
              <Section title="Other reviews" description="Submitted reviews by the other reviewers of this paper.">
                <div className="space-y-4">
                  {ws.otherReviews.map((r, i) => (
                    <Card key={i} className="p-4 sm:p-5">
                      <h3 className="mb-3 font-semibold">{r.reviewerLabel}</h3>
                      <ReviewDisplay review={r.review} timeZone={ws.timezone} showConfidential />
                    </Card>
                  ))}
                </div>
              </Section>
            )}
            <Section title="Discussion">
              {ws.canDiscuss ? (
                <Discussion slug={ws.conferenceSlug} submissionId={ws.paper.submissionId} timeZone={ws.timezone} />
              ) : (
                <p className="text-sm text-muted">Discussion opens after you submit your review.</p>
              )}
            </Section>
          </div>
        </div>
      </div>
    </ReviewFormBridge>
  );
}

function PaperPanel({ ws }: { ws: RevWorkspace }) {
  const p = ws.paper;
  const a = ws.assignment;
  return (
    <div className="space-y-5">
      <div className="space-y-2">
        <div className="flex flex-wrap items-center gap-2 text-sm">
          <span className="font-serif font-semibold tracking-wide text-accent">{ws.conferenceAcronym}</span>
          <span className="text-muted">·</span>
          <span className="font-medium text-muted">Paper #{p.number}</span>
          <AssignmentStatusBadge status={a.status} />
        </div>
        <h1 className="break-words text-2xl font-semibold leading-snug">{p.title}</h1>
        <DueLine a={a} timeZone={ws.timezone} />
      </div>

      {ws.reviewerInstructions && (
        <Alert kind="info">
          <p className="font-semibold">Instructions from the chairs</p>
          <PlainText text={ws.reviewerInstructions} className="mt-1" />
        </Alert>
      )}

      <dl className="grid gap-3 text-sm sm:grid-cols-[6rem_1fr]">
        {p.track && (
          <>
            <dt className="font-medium text-muted">Track</dt>
            <dd>{p.track.name}</dd>
          </>
        )}
        <dt className="font-medium text-muted">Topics</dt>
        <dd className="flex flex-wrap gap-1.5">{p.topics.length ? p.topics.map((t) => <Badge key={t.id}>{t.name}</Badge>) : <span className="text-muted">—</span>}</dd>
        <dt className="font-medium text-muted">Keywords</dt>
        <dd className="flex flex-wrap gap-1.5">
          {p.keywords.length ? p.keywords.map((k) => <Badge key={k} tone="brand">{k}</Badge>) : <span className="text-muted">—</span>}
        </dd>
      </dl>

      <div>
        <h2 className="mb-2 text-lg font-semibold">Abstract</h2>
        <PlainText text={p.abstract} className="text-[15px] leading-relaxed" />
      </div>

      <div>
        <h2 className="mb-2 text-lg font-semibold">Authors</h2>
        {p.authors && p.authors.length > 0 ? (
          <ul className="space-y-1 text-sm">
            {p.authors.map((au, i) => (
              <li key={i}>
                <span className="font-medium">{au.name}</span>
                {(au.affiliation || au.country) && <span className="text-muted"> — {[au.affiliation, au.country].filter(Boolean).join(", ")}</span>}
              </li>
            ))}
          </ul>
        ) : (
          <p className="flex items-center gap-1.5 text-sm text-muted">
            <Lock className="size-4" aria-hidden /> Authors are hidden — double-blind review.
          </p>
        )}
      </div>

      <div>
        <h2 className="mb-2 text-lg font-semibold">Files</h2>
        {ws.files.length === 0 ? (
          <p className="text-sm text-muted">No files available.</p>
        ) : (
          <Card>
            <ul className="divide-y divide-line">
              {ws.files.map((f) => (
                <li key={f.id} className="flex items-center gap-3 px-4 py-3">
                  <FileText className="size-5 shrink-0 text-brand" aria-hidden />
                  <div className="min-w-0 flex-1">
                    <p className="text-sm font-medium">{FILE_LABELS[f.kind]}</p>
                    <p className="truncate text-xs text-muted">
                      Version {f.version} · {formatBytes(f.sizeBytes)} · {formatInstant(f.uploadedAt, ws.timezone)}
                    </p>
                  </div>
                  <a
                    href={revPaths.file(a.id, f.id)}
                    download
                    className="inline-flex shrink-0 items-center gap-1 rounded-md px-2 py-1.5 text-sm font-medium text-brand hover:bg-brand-soft"
                    aria-label={`Download ${FILE_LABELS[f.kind]}`}
                  >
                    <Download className="size-4" aria-hidden />
                    <span className="hidden sm:inline">Download</span>
                  </a>
                </li>
              ))}
            </ul>
          </Card>
        )}
      </div>
    </div>
  );
}

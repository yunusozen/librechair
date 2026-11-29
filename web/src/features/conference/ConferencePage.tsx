import type { ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link, useParams } from "@tanstack/react-router";
import { ArrowLeft, CalendarDays, ExternalLink, Globe, Mail, MapPin, Settings2, ShieldCheck, Upload } from "lucide-react";
import { formatDay, formatDayRange, formatInstant, deadlineText } from "@/lib/dates";
import { Card, CardBody } from "@/components/ui/card";
import { PageSpinner } from "@/components/ui/spinner";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { buttonClass } from "@/components/ui/link-button";
import { PlainText, QueryError, StatusBadge } from "./components";
import { conferenceQuery } from "./queries";

export function ConferencePage() {
  const { slug } = useParams({ from: "/conferences/$slug" });
  const q = useQuery(conferenceQuery(slug));
  if (q.isPending) return <PageSpinner />;
  if (q.isError)
    return (
      <div className="mx-auto max-w-xl space-y-4 py-10">
        <QueryError error={q.error} notFound="This conference does not exist or is not public yet." />
        <Link to="/conferences" className="inline-flex items-center gap-1 text-sm text-brand hover:underline">
          <ArrowLeft className="size-4" /> All conferences
        </Link>
      </div>
    );

  const c = q.data;
  const s = c.summary;
  const isChair = c.myRoles.includes("chair");
  const rel = deadlineText(s.submissionDeadline);
  const website = c.website && (/^https?:\/\//i.test(c.website) ? c.website : `https://${c.website}`);

  return (
    <div className="space-y-8">
      {s.status === "draft" && <Alert kind="info">This conference is a draft and is only visible to its committee and site administrators.</Alert>}

      <header className="space-y-4 border-b border-line pb-8">
        <div className="flex flex-wrap items-center gap-2">
          <span className="font-serif text-lg font-semibold tracking-wide text-accent">{s.acronym}</span>
          <StatusBadge status={s.status} />
          {c.myRoles.includes("pc") && <Badge tone="brand">You are on the PC</Badge>}
        </div>
        <h1 className="max-w-4xl break-words text-3xl font-semibold leading-tight sm:text-4xl">{s.name}</h1>
        {s.seriesName && <p className="text-muted">Part of the {s.seriesName} series</p>}
        <div className="flex flex-wrap gap-x-6 gap-y-2 text-sm">
          <span className="flex items-center gap-1.5">
            <CalendarDays className="size-4 text-muted" aria-hidden /> {formatDayRange(s.startDate, s.endDate)}
          </span>
          {s.location && (
            <span className="flex items-center gap-1.5">
              <MapPin className="size-4 text-muted" aria-hidden /> {s.location}
            </span>
          )}
          {website && (
            <a href={website} target="_blank" rel="noreferrer" className="flex items-center gap-1.5 text-brand hover:underline">
              <Globe className="size-4" aria-hidden /> Conference website <ExternalLink className="size-3" aria-hidden />
            </a>
          )}
        </div>
        <div className="flex flex-wrap gap-3 pt-2">
          {s.isSubmissionOpen && (
            <Link to="/conferences/$slug/submit" params={{ slug }} className={buttonClass("primary")}>
              <Upload className="size-4" aria-hidden /> Submit a paper
            </Link>
          )}
          {isChair && (
            <Link to="/conferences/$slug/manage" params={{ slug }} className={buttonClass("secondary")}>
              <Settings2 className="size-4" aria-hidden /> Manage conference
            </Link>
          )}
        </div>
      </header>

      <div className="grid gap-8 lg:grid-cols-[1fr_20rem]">
        <div className="min-w-0 space-y-8">
          <section>
            <h2 className="mb-3 text-2xl font-semibold">Call for papers</h2>
            {c.description.trim() ? (
              <PlainText text={c.description} className="leading-relaxed" />
            ) : (
              <p className="text-muted">The call for papers will be published soon.</p>
            )}
          </section>

          {c.tracks.length > 0 && (
            <section>
              <h2 className="mb-3 text-2xl font-semibold">Tracks</h2>
              <ul className="space-y-3">
                {[...c.tracks]
                  .sort((a, b) => a.position - b.position)
                  .map((t) => (
                    <li key={t.id} className="rounded-lg border border-line bg-surface p-4">
                      <h3 className="font-semibold">{t.name}</h3>
                      {t.description && <PlainText text={t.description} className="mt-1 text-sm text-muted" />}
                    </li>
                  ))}
              </ul>
            </section>
          )}

          {c.topics.length > 0 && (
            <section>
              <h2 className="mb-3 text-2xl font-semibold">Topics of interest</h2>
              <ul className="flex flex-wrap gap-2">
                {c.topics.map((t) => (
                  <li key={t.id} className="rounded-full border border-line bg-surface px-3 py-1 text-sm">
                    {t.name}
                  </li>
                ))}
              </ul>
            </section>
          )}
        </div>

        <aside className="space-y-4">
          <Card>
            <CardBody className="space-y-4">
              <h2 className="text-lg font-semibold">Key dates</h2>
              <dl className="space-y-3 text-sm">
                <KeyDate label="Submission deadline">
                  {formatInstant(s.submissionDeadline, s.timezone)}
                  {rel && <span className={rel === "closed" ? "block text-muted" : "block font-medium text-success"}>{rel === "closed" ? "Submissions closed" : rel}</span>}
                </KeyDate>
                <KeyDate label="Notification of acceptance">{formatDay(c.notificationDate)}</KeyDate>
                <KeyDate label="Camera-ready deadline">{formatInstant(c.cameraReadyDeadline, s.timezone)}</KeyDate>
                <KeyDate label="Conference">{formatDayRange(s.startDate, s.endDate)}</KeyDate>
              </dl>
              <p className="border-t border-line pt-3 text-xs text-muted">Times are shown in the conference time zone ({s.timezone}).</p>
            </CardBody>
          </Card>
          <Card>
            <CardBody className="space-y-3 text-sm">
              <p className="flex items-start gap-2">
                <ShieldCheck className="mt-0.5 size-4 shrink-0 text-brand" aria-hidden />
                <span>
                  <strong className="font-medium">{c.blindReview === "double" ? "Double-blind review" : "Single-blind review"}</strong>
                  <span className="block text-muted">
                    {c.blindReview === "double" ? "Reviewers and authors do not see each other's identities." : "Reviewers see author names; reviewers stay anonymous."}
                  </span>
                </span>
              </p>
              {c.organizerInstitution && (
                <p>
                  <span className="text-muted">Organised by </span>
                  {c.organizerInstitution}
                </p>
              )}
              {c.contactEmail && (
                <p className="flex items-center gap-2">
                  <Mail className="size-4 shrink-0 text-muted" aria-hidden />
                  <a href={`mailto:${c.contactEmail}`} className="break-all text-brand hover:underline">
                    {c.contactEmail}
                  </a>
                </p>
              )}
            </CardBody>
          </Card>
        </aside>
      </div>
    </div>
  );
}

function KeyDate({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div>
      <dt className="text-xs font-medium uppercase tracking-wide text-muted">{label}</dt>
      <dd className="mt-0.5">{children}</dd>
    </div>
  );
}

export function SubmitPlaceholderPage() {
  const { slug } = useParams({ from: "/conferences/$slug/submit" });
  return (
    <div className="mx-auto max-w-xl py-12 text-center">
      <div className="mx-auto mb-4 grid size-12 place-items-center rounded-full bg-brand-soft text-brand">
        <Upload className="size-6" aria-hidden />
      </div>
      <h1 className="text-3xl font-semibold">Paper submission</h1>
      <p className="mt-3 text-muted">The submission form arrives in the next release.</p>
      <Link to="/conferences/$slug" params={{ slug }} className="mt-6 inline-flex items-center gap-1 text-sm font-medium text-brand hover:underline">
        <ArrowLeft className="size-4" /> Back to the call for papers
      </Link>
    </div>
  );
}

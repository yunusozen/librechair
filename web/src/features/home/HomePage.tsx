import { Link } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { FilePlus2, Library, Settings2 } from "lucide-react";
import type { Schemas } from "@/lib/api";
import { useMe } from "@/lib/auth";
import { MySubmissionsSection } from "@/features/submission/MySubmissionsSection";
import { MyReviewsSection } from "@/features/review/MyReviewsSection";
import { formatDayRange, formatTimestamp } from "@/lib/dates";
import { Badge, type BadgeTone } from "@/components/ui/badge";
import { Card } from "@/components/ui/card";
import { EmptyState } from "@/components/ui/empty-state";
import { buttonClass } from "@/components/ui/link-button";
import { CardGrid, ConferenceCard, QueryError } from "@/features/conference/components";
import { OpenCallsSection } from "@/features/conference/ConferenceListPage";
import { myConferencesQuery, myRequestsQuery } from "@/features/conference/queries";

export function HomePage() {
  const me = useMe();
  return me ? <Dashboard name={me.title ? `${me.title} ${me.lastName}` : me.firstName} /> : <Landing />;
}

function Dashboard({ name }: { name: string }) {
  return (
    <div className="space-y-10">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="text-3xl font-semibold">Welcome, {name}</h1>
          <p className="mt-1 text-muted">Your conferences, requests and open calls for papers.</p>
        </div>
        <Link to="/conferences/new-request" className={buttonClass("primary")}>
          <FilePlus2 className="size-4" aria-hidden /> Request a new conference
        </Link>
      </div>
      <MyReviewsSection />
      <MySubmissionsSection />
      <MyConferences />
      <MyRequests />
      <OpenCallsSection />
    </div>
  );
}

function MyConferences() {
  const q = useQuery(myConferencesQuery);
  return (
    <section className="space-y-4">
      <h2 className="text-2xl font-semibold">My conferences</h2>
      {q.isPending ? (
        <p className="text-sm text-muted">Loading…</p>
      ) : q.isError ? (
        <QueryError error={q.error} />
      ) : q.data.length === 0 ? (
        <EmptyState icon={<Library />} title="No conferences yet">
          Conferences where you are a chair or program committee member will appear here.
        </EmptyState>
      ) : (
        <CardGrid>
          {q.data.map((m) => {
            const chair = m.roles.includes("chair");
            return (
              <ConferenceCard
                key={m.conference.id}
                conf={m.conference}
                roles={m.roles}
                manage={chair}
                extra={
                  chair ? (
                    <span className="inline-flex items-center gap-1 text-sm font-medium text-brand">
                      <Settings2 className="size-4" aria-hidden /> Manage
                    </span>
                  ) : undefined
                }
              />
            );
          })}
        </CardGrid>
      )}
    </section>
  );
}

const requestTone: Record<Schemas["ConfRequest"]["status"], BadgeTone> = { pending: "accent", approved: "success", rejected: "danger" };
const requestLabel: Record<Schemas["ConfRequest"]["status"], string> = { pending: "Pending review", approved: "Approved", rejected: "Rejected" };

function MyRequests() {
  const q = useQuery(myRequestsQuery);
  if (q.isPending || (q.isSuccess && q.data.length === 0)) return null;
  return (
    <section className="space-y-4">
      <h2 className="text-2xl font-semibold">My conference requests</h2>
      {q.isError ? (
        <QueryError error={q.error} />
      ) : (
        <Card className="divide-y divide-line">
          {q.data.map((r) => (
            <div key={r.id} className="flex flex-wrap items-start justify-between gap-3 px-5 py-4">
              <div className="min-w-0">
                <p className="font-medium">
                  <span className="font-serif text-accent">{r.acronym}</span> · {r.name}
                </p>
                <p className="text-sm text-muted">
                  {formatDayRange(r.startDate, r.endDate)} · submitted {formatTimestamp(r.createdAt)}
                </p>
                {r.status === "rejected" && r.adminNote && <p className="mt-1 text-sm text-danger">Reason: {r.adminNote}</p>}
              </div>
              <div className="flex items-center gap-3">
                <Badge tone={requestTone[r.status]}>{requestLabel[r.status]}</Badge>
                {r.status === "approved" && r.conferenceSlug && (
                  <Link to="/conferences/$slug/manage" params={{ slug: r.conferenceSlug }} className="text-sm font-medium text-brand hover:underline">
                    Set up conference
                  </Link>
                )}
              </div>
            </div>
          ))}
        </Card>
      )}
    </section>
  );
}

function Landing() {
  return (
    <div className="space-y-12">
      <div className="py-10 sm:py-16">
        <p className="text-sm font-medium uppercase tracking-widest text-accent">Open-source conference management</p>
        <h1 className="mt-3 max-w-3xl text-4xl font-semibold leading-tight sm:text-5xl">Calls for papers, peer review and certificates, in one place.</h1>
        <p className="mt-5 max-w-2xl text-lg text-muted">
          LibreChair handles submissions, reviewer assignment, AI-assisted reviewing, decisions, acceptance letters and participation certificates for
          academic conferences.
        </p>
        <div className="mt-8 flex flex-wrap gap-3">
          <Link to="/signup" className="rounded-md bg-brand px-5 py-2.5 font-medium text-white hover:bg-brand-hover">
            Create an account
          </Link>
          <Link to="/login" className="rounded-md border border-line bg-surface px-5 py-2.5 font-medium hover:bg-paper">
            Sign in
          </Link>
        </div>
      </div>
      <OpenCallsSection />
      <p className="text-sm text-muted">
        <Link to="/conferences" className="font-medium text-brand hover:underline">
          Browse all conferences
        </Link>
      </p>
    </div>
  );
}

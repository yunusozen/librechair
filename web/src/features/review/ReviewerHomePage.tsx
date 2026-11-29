import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { ArrowLeft, ClipboardList, Lock, Settings2 } from "lucide-react";
import { ApiError } from "@/lib/api";
import { STATUS_LABELS, type ConfStatus } from "@/lib/conference";
import { formatInstant } from "@/lib/dates";
import { Badge } from "@/components/ui/badge";
import { Card } from "@/components/ui/card";
import { EmptyState } from "@/components/ui/empty-state";
import { buttonClass } from "@/components/ui/link-button";
import { PageSpinner } from "@/components/ui/spinner";
import { Tabs } from "@/components/ui/tabs";
import { QueryError, StatusBadge } from "@/features/conference/components";
import { reviewerHomeQuery, revPaths, type RevAssignmentSummary, type RevHome } from "./api";
import { AssignmentStatusBadge, DueLine, RespondButtons, ReviewStateBadge, useRouteParam } from "./components";
import { BiddingTab } from "./BiddingTab";

export type ReviewerTab = "assignments" | "bidding";

/** /conferences/$slug/review?tab=assignments|bidding */
export function ReviewerHomePage() {
  const slug = useRouteParam("slug");
  const search = useSearch({ strict: false }) as Record<string, unknown>;
  const tab: ReviewerTab = search.tab === "bidding" ? "bidding" : "assignments";
  const navigate = useNavigate();
  const q = useQuery(reviewerHomeQuery(slug));

  if (q.isPending) return <PageSpinner />;
  if (q.isError) return <HomeError slug={slug} error={q.error} />;

  const h = q.data;
  const setTab = (t: ReviewerTab) => navigate({ to: revPaths.home(slug), search: { tab: t } as never, replace: true });

  return (
    <div className="mx-auto max-w-5xl space-y-6">
      <Header h={h} />
      <Tabs
        label="Reviewer area"
        value={tab}
        onChange={setTab}
        items={[
          { value: "assignments", label: "My assignments", count: h.assignments.length },
          { value: "bidding", label: "Bidding" },
        ]}
      />
      <div role="tabpanel">{tab === "assignments" ? <AssignmentsTab h={h} onBidding={() => setTab("bidding")} /> : <BiddingTab h={h} />}</div>
    </div>
  );
}

function HomeError({ slug, error }: { slug: string; error: unknown }) {
  const status = error instanceof ApiError ? error.status : 0;
  if (status !== 403) return <div className="mx-auto max-w-3xl"><QueryError error={error} notFound="This conference does not exist." /></div>;
  return (
    <div className="mx-auto max-w-lg py-12 text-center">
      <div className="mx-auto mb-4 grid size-12 place-items-center rounded-full bg-brand-soft text-brand">
        <Lock className="size-6" aria-hidden />
      </div>
      <h1 className="text-2xl font-semibold">You are not on the program committee</h1>
      <p className="mt-2 text-muted">Only program committee members and chairs of this conference can open its reviewer area.</p>
      <Link to={revPaths.conference(slug)} className={buttonClass("secondary", "mt-6")}>
        Back to the conference page
      </Link>
    </div>
  );
}

function Header({ h }: { h: RevHome }) {
  const status = h.status as ConfStatus;
  return (
    <div className="space-y-4 border-b border-line pb-5">
      <Link to={revPaths.conference(h.slug)} className="inline-flex items-center gap-1 text-sm text-muted hover:text-ink">
        <ArrowLeft className="size-4" aria-hidden /> Conference page
      </Link>
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2">
            <span className="font-serif text-sm font-semibold tracking-wide text-accent">{h.acronym}</span>
            {status in STATUS_LABELS ? <StatusBadge status={status} /> : <Badge>{h.status}</Badge>}
            {h.blindReview === "double" && <Badge tone="neutral">Double-blind</Badge>}
          </div>
          <h1 className="mt-1 break-words text-2xl font-semibold sm:text-3xl">{h.name}</h1>
          <p className="mt-1 text-muted">Reviewer area</p>
        </div>
        {h.isChair && (
          <Link to={revPaths.manage(h.slug)} className={buttonClass("secondary")}>
            <Settings2 className="size-4" aria-hidden /> Chair area
          </Link>
        )}
      </div>
      <dl className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <Stat label="Review deadline" value={h.reviewDeadline ? formatInstant(h.reviewDeadline, h.timezone) : "Not set"} wide />
        <Stat label="Assigned to me" value={h.stats.assigned} />
        <Stat label="Submitted" value={`${h.stats.submitted} / ${h.stats.assigned}`} />
        <Stat label="Awaiting my response" value={h.stats.pending} highlight={h.stats.pending > 0} />
      </dl>
    </div>
  );
}

function Stat({ label, value, wide, highlight }: { label: string; value: string | number; wide?: boolean; highlight?: boolean }) {
  return (
    <div className={wide ? "col-span-2 rounded-lg border border-line bg-surface px-4 py-3 sm:col-span-1" : "rounded-lg border border-line bg-surface px-4 py-3"}>
      <dt className="text-xs font-medium uppercase tracking-wide text-muted">{label}</dt>
      <dd className={highlight ? "mt-1 font-semibold text-[#8a6320]" : typeof value === "number" ? "mt-1 text-xl font-semibold" : "mt-1 text-sm font-medium"}>
        {value}
      </dd>
    </div>
  );
}

function AssignmentsTab({ h, onBidding }: { h: RevHome; onBidding: () => void }) {
  if (h.assignments.length === 0) {
    return (
      <EmptyState
        icon={<ClipboardList />}
        title="No papers assigned yet"
        action={
          h.biddingOpen ? (
            <button type="button" onClick={onBidding} className={buttonClass("primary")}>
              Bid on papers
            </button>
          ) : undefined
        }
      >
        {h.biddingOpen
          ? "Bidding is open. Tell the chairs which papers you would like to review; assignments will appear here."
          : "The chairs have not assigned you any papers. Assignments will appear here and you will be notified by email."}
      </EmptyState>
    );
  }
  const pending = h.assignments.filter((a) => a.status === "pending");
  const rest = h.assignments.filter((a) => a.status !== "pending");
  return (
    <div className="space-y-6">
      {pending.length > 0 && (
        <div className="space-y-3">
          <h2 className="text-lg font-semibold">Awaiting your response</h2>
          {pending.map((a) => (
            <AssignmentCard key={a.id} a={a} tz={h.timezone} />
          ))}
        </div>
      )}
      {rest.length > 0 && (
        <div className="space-y-3">
          {pending.length > 0 && <h2 className="text-lg font-semibold">Your reviews</h2>}
          {rest.map((a) => (
            <AssignmentCard key={a.id} a={a} tz={h.timezone} />
          ))}
        </div>
      )}
    </div>
  );
}

function AssignmentCard({ a, tz }: { a: RevAssignmentSummary; tz: string }) {
  const declined = a.status === "declined";
  return (
    <Card className={declined ? "relative p-4 opacity-70 sm:p-5" : "relative p-4 transition-shadow hover:shadow-md sm:p-5"}>
      <div className="flex flex-wrap items-center gap-2">
        <span className="text-sm font-semibold text-muted">#{a.number}</span>
        <AssignmentStatusBadge status={a.status} />
        {!declined && <ReviewStateBadge state={a.reviewStatus} />}
      </div>
      <h3 className="mt-1.5 break-words text-lg font-semibold leading-snug">
        <Link to={revPaths.workspace(a.id)} className="after:absolute after:inset-0 hover:text-brand focus-visible:outline-none">
          {a.title}
        </Link>
      </h3>
      <DueLine a={a} timeZone={a.timezone || tz} className="mt-2" />
      {a.status === "pending" && (
        <div className="relative z-10 mt-3">
          <RespondButtons assignment={a} size="sm" />
        </div>
      )}
    </Card>
  );
}

import type { ReactNode } from "react";
import { Link } from "@tanstack/react-router";
import { CalendarDays, Clock, MapPin } from "lucide-react";
import type { Schemas } from "@/lib/api";
import { STATUS_LABELS, ROLE_LABELS, type ConfRole, type ConfStatus } from "@/lib/conference";
import { deadlineText, formatDayRange, formatInstant } from "@/lib/dates";
import { Badge, type BadgeTone } from "@/components/ui/badge";
import { Card } from "@/components/ui/card";
import { ApiError } from "@/lib/api";
import { Alert } from "@/components/ui/alert";

const statusTones: Record<ConfStatus, BadgeTone> = {
  draft: "neutral",
  open: "success",
  review: "brand",
  decisions: "brand",
  camera_ready: "accent",
  finished: "neutral",
  archived: "neutral",
};

export function StatusBadge({ status }: { status: ConfStatus }) {
  return <Badge tone={statusTones[status]}>{STATUS_LABELS[status]}</Badge>;
}

export function RoleBadges({ roles }: { roles: ConfRole[] }) {
  return (
    <span className="inline-flex flex-wrap gap-1">
      {roles.map((r) => (
        <Badge key={r} tone={r === "chair" ? "accent" : "brand"}>
          {r === "chair" ? "Chair" : "PC"}
        </Badge>
      ))}
    </span>
  );
}

export function roleLabel(r: ConfRole) {
  return ROLE_LABELS[r];
}

/** "Submission deadline: 15 March 2027, 23:59 GMT+3 · closes in 12 days" */
export function DeadlineLine({ conf }: { conf: Schemas["ConfSummary"] }) {
  if (!conf.submissionDeadline) return null;
  const rel = deadlineText(conf.submissionDeadline);
  return (
    <p className="flex items-start gap-1.5 text-sm">
      <Clock className="mt-0.5 size-4 shrink-0 text-muted" aria-hidden />
      <span>
        <span className="text-muted">Submission deadline: </span>
        {formatInstant(conf.submissionDeadline, conf.timezone)}
        {rel && (
          <span className={rel === "closed" ? "text-muted" : "font-medium text-success"}>
            {" · "}
            {rel}
          </span>
        )}
      </span>
    </p>
  );
}

/** Card for public lists. `to` decides whether the card links to the public or manage page. */
export function ConferenceCard({ conf, roles, manage, extra }: { conf: Schemas["ConfSummary"]; roles?: ConfRole[]; manage?: boolean; extra?: ReactNode }) {
  return (
    <Card className="relative flex h-full flex-col p-5 transition-shadow hover:shadow-md">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-serif text-sm font-semibold tracking-wide text-accent">{conf.acronym}</span>
        <StatusBadge status={conf.status} />
        {roles && roles.length > 0 && <RoleBadges roles={roles} />}
      </div>
      <h3 className="mt-2 text-lg font-semibold leading-snug">
        <Link
          to={manage ? "/conferences/$slug/manage" : "/conferences/$slug"}
          params={{ slug: conf.slug }}
          className="after:absolute after:inset-0 hover:text-brand focus-visible:outline-none"
        >
          {conf.name}
        </Link>
      </h3>
      {conf.seriesName && <p className="text-sm text-muted">{conf.seriesName}</p>}
      <div className="mt-3 space-y-1.5 text-sm">
        <p className="flex items-start gap-1.5">
          <CalendarDays className="mt-0.5 size-4 shrink-0 text-muted" aria-hidden />
          {formatDayRange(conf.startDate, conf.endDate)}
        </p>
        {conf.location && (
          <p className="flex items-start gap-1.5">
            <MapPin className="mt-0.5 size-4 shrink-0 text-muted" aria-hidden />
            {conf.location}
          </p>
        )}
        <DeadlineLine conf={conf} />
      </div>
      {extra && <div className="relative z-10 mt-auto pt-4">{extra}</div>}
    </Card>
  );
}

/** Wrapper that makes the whole card clickable via the title link's ::after. */
export function CardGrid({ children }: { children: ReactNode }) {
  return <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">{children}</div>;
}

/** Open calls first (earliest deadline first), then the rest. */
export function sortForCfp(list: Schemas["ConfSummary"][]) {
  const t = (c: Schemas["ConfSummary"]) => (c.submissionDeadline ? new Date(c.submissionDeadline).getTime() : Infinity);
  return [...list].sort((a, b) => Number(b.isSubmissionOpen) - Number(a.isSubmissionOpen) || t(a) - t(b));
}

/** Renders plain text keeping paragraphs (blank lines) and single line breaks. */
export function PlainText({ text, className }: { text: string; className?: string }) {
  const paragraphs = text.trim().split(/\n\s*\n/);
  return (
    <div className={className}>
      {paragraphs.map((p, i) => (
        <p key={i} className="mb-3 whitespace-pre-line break-words last:mb-0">
          {p}
        </p>
      ))}
    </div>
  );
}

/** Friendly error box for failed queries. */
export function QueryError({ error, notFound = "Not found." }: { error: unknown; notFound?: string }) {
  const msg = error instanceof ApiError ? (error.status === 404 ? notFound : error.message) : "Could not reach the server. Please try again.";
  return <Alert kind="error">{msg}</Alert>;
}

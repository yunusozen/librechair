import { useState } from "react";
import { Link } from "@tanstack/react-router";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Check, ChevronRight, CopyPlus, ListTree, Settings2, Users } from "lucide-react";
import { call, client } from "@/lib/api";
import { PHASES, STATUS_LABELS, settingsToInput, type ConfStatus } from "@/lib/conference";
import { formatDay, formatDayRange, formatInstant } from "@/lib/dates";
import { cn } from "@/lib/cn";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card, CardBody } from "@/components/ui/card";
import { Select } from "@/components/ui/select";
import { keys } from "@/features/conference/queries";
import { useManaged, useManagedSlug } from "./ManageLayout";
import { overviewQuery, reviewPaths } from "./review/api";

const phaseHints: Record<ConfStatus, string> = {
  draft: "Set up the call for papers, deadlines and committee. Only the committee can see the conference.",
  open: "The call for papers is public and authors can submit.",
  review: "Submissions are closed; the program committee reviews papers.",
  decisions: "Chairs make accept/reject decisions and notify authors.",
  camera_ready: "Accepted authors upload their final versions.",
  finished: "The conference has taken place. Certificates can be issued.",
  archived: "The conference is archived and hidden from public lists.",
};

export function OverviewPage() {
  const s = useManaged();
  const slug = useManagedSlug();
  const qc = useQueryClient();
  const [target, setTarget] = useState<ConfStatus>(s.status);
  const [msg, setMsg] = useState<string | null>(null);
  const idx = PHASES.indexOf(s.status);
  const next = idx >= 0 && idx < PHASES.length - 1 ? PHASES[idx + 1] : null;

  const change = useMutation({
    mutationFn: (status: ConfStatus) =>
      call(client.PUT("/api/conferences/{slug}/settings", { params: { path: { slug } }, body: { ...settingsToInput(s), status } })),
    onSuccess: (data) => {
      qc.setQueryData(keys.settings(slug), data);
      qc.invalidateQueries({ queryKey: keys.conference(slug) });
      qc.invalidateQueries({ queryKey: keys.publicList });
      qc.invalidateQueries({ queryKey: keys.mine });
      setTarget(data.status);
      setMsg(`Phase changed to “${STATUS_LABELS[data.status]}”.`);
    },
  });

  return (
    <div className="space-y-6">
      <Card>
        <CardBody className="space-y-5">
          <div>
            <h2 className="text-xl font-semibold">Phase</h2>
            <p className="mt-1 text-sm text-muted">{phaseHints[s.status]}</p>
          </div>
          <ol className="grid grid-cols-2 gap-2 sm:grid-cols-3 lg:grid-cols-6" aria-label="Conference phases">
            {PHASES.map((p, i) => {
              const state = s.status === "archived" || i < idx ? "done" : i === idx ? "current" : "todo";
              return (
                <li
                  key={p}
                  aria-current={state === "current" ? "step" : undefined}
                  className={cn(
                    "flex items-center gap-2 rounded-md border px-2.5 py-2 text-xs font-medium",
                    state === "current" && "border-brand bg-brand text-white",
                    state === "done" && "border-line bg-brand-soft text-brand",
                    state === "todo" && "border-line text-muted",
                  )}
                >
                  <span
                    className={cn(
                      "grid size-5 shrink-0 place-items-center rounded-full text-[0.65rem]",
                      state === "current" ? "bg-white/20" : state === "done" ? "bg-brand text-white" : "bg-paper",
                    )}
                  >
                    {state === "done" ? <Check className="size-3" aria-hidden /> : i + 1}
                  </span>
                  {STATUS_LABELS[p]}
                </li>
              );
            })}
          </ol>
          {s.status === "archived" && <p className="text-sm text-muted">This conference is archived.</p>}

          {msg && <Alert kind="success">{msg}</Alert>}
          {change.error && <Alert kind="error">{change.error.message}</Alert>}

          <div className="flex flex-wrap items-end gap-3 border-t border-line pt-4">
            {next && (
              <Button onClick={() => change.mutate(next)} loading={change.isPending && change.variables === next}>
                Move to “{STATUS_LABELS[next]}” <ChevronRight className="size-4" aria-hidden />
              </Button>
            )}
            <div className="flex flex-wrap items-end gap-2">
              <div>
                <label htmlFor="phase-select" className="mb-1 block text-xs font-medium text-muted">
                  Or set phase
                </label>
                <Select id="phase-select" value={target} onChange={(e) => setTarget(e.target.value as ConfStatus)} className="w-52">
                  {[...PHASES, "archived" as const].map((p) => (
                    <option key={p} value={p}>
                      {STATUS_LABELS[p]}
                    </option>
                  ))}
                </Select>
              </div>
              <Button
                variant="secondary"
                disabled={target === s.status}
                loading={change.isPending && change.variables === target && target !== next}
                onClick={() => change.mutate(target)}
              >
                Change phase
              </Button>
            </div>
          </div>
        </CardBody>
      </Card>

      <div className="grid gap-6 lg:grid-cols-2">
        <Card>
          <CardBody>
            <h2 className="mb-3 text-xl font-semibold">Key dates</h2>
            <dl className="space-y-2.5 text-sm">
              <Row label="Conference">{formatDayRange(s.startDate, s.endDate)}</Row>
              <Row label="Submission deadline">{formatInstant(s.submissionDeadline, s.timezone)}</Row>
              <Row label="Review deadline">{formatInstant(s.reviewDeadline, s.timezone)}</Row>
              <Row label="Notification">{formatDay(s.notificationDate)}</Row>
              <Row label="Camera-ready">{formatInstant(s.cameraReadyDeadline, s.timezone)}</Row>
            </dl>
            <p className="mt-3 text-xs text-muted">Time zone: {s.timezone}</p>
            <Link to="/conferences/$slug/manage/settings" params={{ slug }} className="mt-3 inline-block text-sm font-medium text-brand hover:underline">
              Edit dates
            </Link>
          </CardBody>
        </Card>
        <Card>
          <CardBody>
            <h2 className="mb-3 text-xl font-semibold">Set up</h2>
            <ul className="divide-y divide-line">
              <Shortcut to="/conferences/$slug/manage/settings" slug={slug} icon={<Settings2 />} title="Settings" text="Call text, deadlines, review process, AI" />
              <Shortcut
                to="/conferences/$slug/manage/tracks"
                slug={slug}
                icon={<ListTree />}
                title="Tracks & topics"
                text={`${s.tracks.length} ${s.tracks.length === 1 ? "track" : "tracks"}, ${s.topics.length} ${s.topics.length === 1 ? "topic" : "topics"}`}
              />
              <Shortcut to="/conferences/$slug/manage/committee" slug={slug} icon={<Users />} title="Committee" text="Chairs, PC members and invitations" />
              <Shortcut to="/conferences/$slug/manage/clone" slug={slug} icon={<CopyPlus />} title="Next edition" text="Create the next conference from this one" />
            </ul>
          </CardBody>
        </Card>
      </div>
      {s.status !== "draft" && s.status !== "open" && <ReviewProgressCard slug={slug} />}
    </div>
  );
}

function ReviewProgressCard({ slug }: { slug: string }) {
  const q = useQuery(overviewQuery(slug));
  if (!q.data) return null;
  const t = q.data.totals;
  const pct = t.assignments ? Math.round((t.submittedReviews / t.assignments) * 100) : 0;
  return (
    <Card>
      <CardBody>
        <div className="flex flex-wrap items-baseline justify-between gap-2">
          <h2 className="text-xl font-semibold">Review progress</h2>
          <Link to={reviewPaths.overview(slug)} className="text-sm font-medium text-brand hover:underline">
            Open reviews
          </Link>
        </div>
        <p className="mt-2 text-sm text-muted">
          {t.submittedReviews} of {t.assignments} reviews submitted · {t.fullyAssigned} of {t.papers} papers fully assigned
          {t.overdue > 0 && <span className="font-medium text-danger"> · {t.overdue} overdue</span>}
        </p>
        <div className="mt-2 h-2 overflow-hidden rounded-full bg-paper ring-1 ring-line" role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={pct} aria-label="Reviews submitted">
          <div className="h-full bg-brand" style={{ width: `${pct}%` }} />
        </div>
      </CardBody>
    </Card>
  );
}

function Row({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="flex flex-wrap justify-between gap-x-4 gap-y-0.5">
      <dt className="text-muted">{label}</dt>
      <dd className="text-right">{children}</dd>
    </div>
  );
}

type ManageTo = "/conferences/$slug/manage/settings" | "/conferences/$slug/manage/tracks" | "/conferences/$slug/manage/committee" | "/conferences/$slug/manage/clone";

function Shortcut({ to, slug, icon, title, text }: { to: ManageTo; slug: string; icon: React.ReactNode; title: string; text: string }) {
  return (
    <li>
      <Link to={to} params={{ slug }} className="flex items-center gap-3 py-3 hover:text-brand">
        <span className="grid size-8 shrink-0 place-items-center rounded-md bg-brand-soft text-brand [&>svg]:size-4">{icon}</span>
        <span className="min-w-0 flex-1">
          <span className="block text-sm font-medium">{title}</span>
          <span className="block text-sm text-muted">{text}</span>
        </span>
        <ChevronRight className="size-4 text-muted" aria-hidden />
      </Link>
    </li>
  );
}

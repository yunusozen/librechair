import type { ReactNode } from "react";
import { Link, useLocation } from "@tanstack/react-router";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, Clock, Lock, LogIn } from "lucide-react";
import { useMe } from "@/lib/auth";
import { deadlineText, formatInstant } from "@/lib/dates";
import { PageHeader } from "@/components/ui/page-header";
import { PageSpinner } from "@/components/ui/spinner";
import { buttonClass } from "@/components/ui/link-button";
import { QueryError } from "@/features/conference/components";
import { createSubmission, subKeys, submissionSettingsQuery, type SubInput, type SubSettings } from "./api";
import { setFlash, subPaths, useGo, useRouteParam } from "./nav";
import { SubmissionForm, authorFromMe } from "./SubmissionForm";

/** /conferences/$slug/submit */
export function SubmitPage() {
  const slug = useRouteParam("slug");
  const me = useMe();
  const location = useLocation();
  const q = useQuery({ ...submissionSettingsQuery(slug), enabled: !!me });

  if (!me) {
    return (
      <CenteredMessage icon={<LogIn className="size-6" aria-hidden />} title="Sign in to submit a paper">
        <p>You need a LibreChair account to submit. Your submissions and their status will be listed on your dashboard.</p>
        <div className="mt-6 flex flex-wrap justify-center gap-3">
          <Link to="/login" search={{ redirect: location.href }} className={buttonClass("primary")}>
            Sign in
          </Link>
          <Link to="/signup" className={buttonClass("secondary")}>
            Create an account
          </Link>
        </div>
      </CenteredMessage>
    );
  }
  if (q.isPending) return <PageSpinner />;
  if (q.isError)
    return (
      <div className="mx-auto max-w-3xl">
        <QueryError error={q.error} notFound="This conference does not exist or is not accepting submissions." />
      </div>
    );

  const s = q.data;
  if (!s.isOpen) return <ClosedMessage s={s} />;
  return <OpenForm s={s} me={me} />;
}

function OpenForm({ s, me }: { s: SubSettings; me: NonNullable<ReturnType<typeof useMe>> }) {
  const qc = useQueryClient();
  const go = useGo();
  const rel = deadlineText(s.submissionDeadline);
  const initial: SubInput = { title: "", abstract: "", keywords: [], trackId: null, topicIds: [], authors: [authorFromMe(me)] };

  return (
    <div className="mx-auto max-w-3xl space-y-6">
      <BackLink slug={s.slug} acronym={s.acronym} />
      <PageHeader
        eyebrow={s.acronym}
        title="Submit a paper"
        description={
          <span className="block space-y-1">
            <span className="block">{s.name}</span>
            {s.submissionDeadline && (
              <span className="flex items-start gap-1.5 text-sm">
                <Clock className="mt-0.5 size-4 shrink-0" aria-hidden />
                <span>
                  Deadline: {formatInstant(s.submissionDeadline, s.timezone)}
                  {rel && rel !== "closed" && <span className="font-medium text-success"> · {rel}</span>}
                </span>
              </span>
            )}
          </span>
        }
      />
      <SubmissionForm
        settings={s}
        initial={initial}
        withFile
        submitLabel="Submit paper"
        cancelTo={subPaths.conference(s.slug)}
        onSubmit={async (input, paper, onProgress) => {
          const created = await createSubmission(s.slug, input, paper!, onProgress);
          qc.setQueryData(subKeys.detail(created.id), created);
          qc.invalidateQueries({ queryKey: subKeys.mine });
          qc.invalidateQueries({ queryKey: subKeys.conference(s.slug) });
          setFlash(created.id, `Submission #${created.number} received. A confirmation email is on its way.`);
          go(subPaths.detail(created.id));
        }}
      />
    </div>
  );
}

function ClosedMessage({ s }: { s: SubSettings }) {
  return (
    <CenteredMessage icon={<Lock className="size-6" aria-hidden />} title="Submissions are closed">
      <p>
        <span className="font-serif font-semibold text-accent">{s.acronym}</span> is not accepting submissions at the moment.
      </p>
      {s.submissionDeadline && (
        <p className="mt-2">
          {new Date(s.submissionDeadline).getTime() < Date.now() ? "The deadline was " : "Submission deadline: "}
          <span className="font-medium text-ink">{formatInstant(s.submissionDeadline, s.timezone)}</span>.
        </p>
      )}
      <div className="mt-6 flex justify-center">
        <BackLink slug={s.slug} acronym={s.acronym} />
      </div>
    </CenteredMessage>
  );
}

function BackLink({ slug, acronym }: { slug: string; acronym: string }) {
  return (
    <Link to="/conferences/$slug" params={{ slug }} className="inline-flex items-center gap-1 text-sm font-medium text-brand hover:underline">
      <ArrowLeft className="size-4" aria-hidden /> Back to the {acronym} call for papers
    </Link>
  );
}

function CenteredMessage({ icon, title, children }: { icon: ReactNode; title: string; children: ReactNode }) {
  return (
    <div className="mx-auto max-w-xl py-12 text-center">
      <div className="mx-auto mb-4 grid size-12 place-items-center rounded-full bg-brand-soft text-brand">{icon}</div>
      <h1 className="text-3xl font-semibold">{title}</h1>
      <div className="mt-3 text-muted">{children}</div>
    </div>
  );
}

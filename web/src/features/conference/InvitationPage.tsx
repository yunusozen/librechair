import { useState } from "react";
import { Link, useLocation, useNavigate, useParams } from "@tanstack/react-router";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { MailOpen } from "lucide-react";
import { ApiError, call, client } from "@/lib/api";
import { useMe } from "@/lib/auth";
import { ROLE_LABELS } from "@/lib/conference";
import { formatDayRange } from "@/lib/dates";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { PageSpinner } from "@/components/ui/spinner";
import { buttonClass } from "@/components/ui/link-button";
import { PlainText, QueryError } from "./components";
import { keys } from "./queries";

const statusText = {
  accepted: "This invitation has already been accepted.",
  declined: "This invitation was declined.",
  revoked: "This invitation was withdrawn by the conference chairs.",
} as const;

export function InvitationPage() {
  const { token } = useParams({ from: "/invitations/$token" });
  const me = useMe();
  const location = useLocation();
  const navigate = useNavigate();
  const qc = useQueryClient();
  const [declined, setDeclined] = useState(false);

  const q = useQuery({
    queryKey: keys.invitation(token),
    queryFn: () => call(client.GET("/api/invitations/{token}", { params: { path: { token } } })),
    retry: false,
  });

  const accept = useMutation({
    mutationFn: () => call(client.POST("/api/invitations/{token}/accept", { params: { path: { token } } })),
    onSuccess: (conf) => {
      qc.invalidateQueries({ queryKey: keys.mine });
      qc.invalidateQueries({ queryKey: keys.conference(conf.slug) });
      if (q.data?.role === "chair") navigate({ to: "/conferences/$slug/manage", params: { slug: conf.slug } });
      else navigate({ to: "/conferences/$slug", params: { slug: conf.slug } });
    },
  });
  const decline = useMutation({
    mutationFn: () => call(client.POST("/api/invitations/{token}/decline", { params: { path: { token } } })),
    onSuccess: () => setDeclined(true),
  });

  if (q.isPending) return <PageSpinner />;
  if (q.isError)
    return (
      <Shell>
        <QueryError error={q.error} notFound="This invitation link is invalid or has been replaced by a newer one." />
      </Shell>
    );

  const inv = q.data;
  const c = inv.conference;
  const mutationError = accept.error ?? decline.error;

  return (
    <Shell>
      <div className="text-center">
        <p className="text-sm font-medium uppercase tracking-widest text-accent">Invitation</p>
        <h1 className="mt-2 text-2xl font-semibold sm:text-3xl">
          Join {c.acronym} as {inv.role === "chair" ? "a chair" : "a PC member"}
        </h1>
        <p className="mt-2 text-muted">
          <strong className="font-medium text-ink">{inv.invitedBy}</strong> invites {inv.name ? <strong className="font-medium text-ink">{inv.name}</strong> : "you"} (
          {inv.email}) to the {inv.role === "chair" ? "organising chairs" : "program committee"} of:
        </p>
      </div>

      <div className="mt-5 rounded-lg border border-line bg-paper p-4">
        <p className="font-serif text-lg font-semibold">{c.name}</p>
        <p className="mt-1 text-sm text-muted">
          {formatDayRange(c.startDate, c.endDate)}
          {c.location && ` · ${c.location}`}
        </p>
        <p className="mt-2 text-sm">
          Role: <strong className="font-medium">{ROLE_LABELS[inv.role]}</strong>
        </p>
      </div>

      {inv.message?.trim() && (
        <blockquote className="mt-4 border-l-2 border-accent pl-4 text-sm italic text-ink">
          <PlainText text={inv.message} />
          <footer className="mt-1 not-italic text-muted">— {inv.invitedBy}</footer>
        </blockquote>
      )}

      <div className="mt-6 space-y-3">
        {mutationError && <Alert kind="error">{mutationError instanceof ApiError ? mutationError.message : "Something went wrong. Please try again."}</Alert>}

        {declined ? (
          <Alert kind="info">You declined the invitation. The chairs have been notified. Thank you for letting them know.</Alert>
        ) : inv.status !== "pending" ? (
          <>
            <Alert kind="info">{statusText[inv.status]}</Alert>
            <Link to="/conferences/$slug" params={{ slug: c.slug }} className="block text-center text-sm font-medium text-brand hover:underline">
              Go to the conference page
            </Link>
          </>
        ) : !me ? (
          <>
            <p className="text-center text-sm text-muted">Sign in to accept or decline. If you are new to LibreChair, create an account first — then open this link again.</p>
            <div className="flex flex-col gap-2 sm:flex-row sm:justify-center">
              <Link to="/login" search={{ redirect: location.href }} className={buttonClass("primary")}>
                Sign in
              </Link>
              <Link to="/signup" className={buttonClass("secondary")}>
                Create account
              </Link>
            </div>
          </>
        ) : (
          <>
            {me.email.toLowerCase() !== inv.email.toLowerCase() && (
              <Alert kind="info">
                You are signed in as {me.email}, but the invitation was sent to {inv.email}. Accepting adds your current account to the committee.
              </Alert>
            )}
            <div className="flex flex-col gap-2 sm:flex-row sm:justify-center">
              <Button onClick={() => accept.mutate()} loading={accept.isPending} disabled={decline.isPending}>
                Accept invitation
              </Button>
              <Button variant="secondary" onClick={() => decline.mutate()} loading={decline.isPending} disabled={accept.isPending}>
                Decline
              </Button>
            </div>
          </>
        )}
      </div>
    </Shell>
  );
}

function Shell({ children }: { children: React.ReactNode }) {
  return (
    <div className="mx-auto w-full max-w-lg pt-4 sm:pt-10">
      <div className="mb-4 flex justify-center text-brand">
        <MailOpen className="size-8" aria-hidden />
      </div>
      <div className="rounded-xl border border-line bg-surface p-6 shadow-[0_1px_2px_rgba(22,32,46,0.04)] sm:p-8">{children}</div>
    </div>
  );
}

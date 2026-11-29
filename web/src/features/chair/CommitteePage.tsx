import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { MailPlus, Pencil, RotateCw, Trash2, UserMinus, Users } from "lucide-react";
import { ApiError, call, client, type Schemas } from "@/lib/api";
import { useMe } from "@/lib/auth";
import { ROLE_LABELS, type ConfRole } from "@/lib/conference";
import { formatTimestamp } from "@/lib/dates";
import { Alert } from "@/components/ui/alert";
import { Badge, type BadgeTone } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardBody } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { ConfirmDialog, Dialog } from "@/components/ui/dialog";
import { EmptyState } from "@/components/ui/empty-state";
import { Field } from "@/components/ui/field";
import { SelectField } from "@/components/ui/select";
import { TextareaField } from "@/components/ui/textarea";
import { PageSpinner } from "@/components/ui/spinner";
import { SectionHeading } from "@/components/ui/page-header";
import { QueryError } from "@/features/conference/components";
import { committeeQuery, keys } from "@/features/conference/queries";
import { useManaged, useManagedSlug } from "./ManageLayout";

type Member = Schemas["ConfMember"];
type Invitation = Schemas["ConfInvitation"];

function friendlyError(err: unknown): string {
  if (err instanceof ApiError) {
    if (err.code === "last_chair") return "A conference needs at least one chair. Make another member a chair before removing this role.";
    return err.message;
  }
  return "Network error. Please try again.";
}

export function CommitteePage() {
  const slug = useManagedSlug();
  const q = useQuery(committeeQuery(slug));
  if (q.isPending) return <PageSpinner />;
  if (q.isError) return <QueryError error={q.error} />;
  return (
    <div className="space-y-6">
      <MembersSection members={q.data.members} />
      <InvitePanel />
      <InvitationsSection invitations={q.data.invitations} />
    </div>
  );
}

function useMemberUpdate(onError: (msg: string | null) => void) {
  const slug = useManagedSlug();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ userId, body }: { userId: string; body: Schemas["ConfMemberInput"] }) =>
      call(client.PUT("/api/conferences/{slug}/members/{userId}", { params: { path: { slug, userId } }, body })),
    onMutate: () => onError(null),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: keys.committee(slug) });
      qc.invalidateQueries({ queryKey: keys.mine });
    },
    onError: (e) => onError(friendlyError(e)),
  });
}

function MembersSection({ members }: { members: Member[] }) {
  const s = useManaged();
  const slug = useManagedSlug();
  const qc = useQueryClient();
  const me = useMe();
  const [error, setError] = useState<string | null>(null);
  const [editing, setEditing] = useState<Member | null>(null);
  const [removing, setRemoving] = useState<Member | null>(null);
  const update = useMemberUpdate(setError);
  const remove = useMutation({
    mutationFn: (userId: string) => call(client.DELETE("/api/conferences/{slug}/members/{userId}", { params: { path: { slug, userId } } })),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: keys.committee(slug) });
      setRemoving(null);
    },
  });
  const topicName = new Map(s.topics.map((t) => [t.id, t.name]));
  const sorted = [...members].sort(
    (a, b) => Number(b.roles.includes("chair")) - Number(a.roles.includes("chair")) || a.user.lastName.localeCompare(b.user.lastName),
  );

  const toggleRole = (m: Member, role: ConfRole, on: boolean) => {
    const roles = on ? [...new Set([...m.roles, role])] : m.roles.filter((r) => r !== role);
    if (roles.length === 0) return;
    update.mutate({ userId: m.user.id, body: { roles, maxReviews: m.maxReviews ?? null, topicIds: m.topicIds } });
  };

  return (
    <Card>
      <CardBody>
        <SectionHeading
          title="Committee members"
          description={`${members.length} ${members.length === 1 ? "member" : "members"}. Chairs manage the conference; PC members review papers.`}
        />
        {error && (
          <Alert kind="error" className="mb-4">
            {error}
          </Alert>
        )}
        {sorted.length === 0 ? (
          <EmptyState icon={<Users />} title="No members yet">
            Invite program committee members below.
          </EmptyState>
        ) : (
          <>
            <div className="hidden grid-cols-[minmax(0,1.6fr)_9rem_6rem_minmax(0,1fr)_5.5rem] gap-3 border-b border-line pb-2 text-xs font-medium uppercase tracking-wide text-muted lg:grid">
              <span>Member</span>
              <span>Roles</span>
              <span>Max reviews</span>
              <span>Expertise</span>
              <span className="sr-only">Actions</span>
            </div>
            <ul className="divide-y divide-line">
              {sorted.map((m) => {
                const busy = update.isPending && update.variables?.userId === m.user.id;
                return (
                  <li
                    key={m.user.id}
                    className="grid grid-cols-1 gap-3 py-4 sm:grid-cols-2 lg:grid-cols-[minmax(0,1.6fr)_9rem_6rem_minmax(0,1fr)_5.5rem] lg:items-center"
                  >
                    <div className="min-w-0 sm:col-span-2 lg:col-span-1">
                      <p className="font-medium">
                        {[m.user.title, m.user.firstName, m.user.lastName].filter(Boolean).join(" ")}
                        {me?.id === m.user.id && <span className="ml-1.5 text-xs font-normal text-muted">(you)</span>}
                      </p>
                      {m.user.affiliation && <p className="truncate text-sm text-muted">{m.user.affiliation}</p>}
                      <a href={`mailto:${m.user.email}`} className="block truncate text-sm text-brand hover:underline">
                        {m.user.email}
                      </a>
                    </div>
                    <fieldset className="flex gap-4 lg:flex-col lg:gap-1.5" disabled={busy}>
                      <legend className="sr-only">Roles of {m.user.firstName} {m.user.lastName}</legend>
                      {(["chair", "pc"] as const).map((r) => (
                        <Checkbox
                          key={r}
                          label={r === "chair" ? "Chair" : "PC"}
                          checked={m.roles.includes(r)}
                          disabled={busy || (m.roles.length === 1 && m.roles[0] === r)}
                          onChange={(e) => toggleRole(m, r, e.target.checked)}
                        />
                      ))}
                    </fieldset>
                    <p className="text-sm">
                      <span className="text-muted lg:hidden">Max reviews: </span>
                      {m.maxReviews ?? <span className="text-muted">No limit</span>}
                    </p>
                    <div className="flex flex-wrap gap-1">
                      {m.topicIds.length === 0 ? (
                        <span className="text-sm text-muted">No expertise set</span>
                      ) : (
                        m.topicIds.map((id) => (
                          <Badge key={id} tone="brand">
                            {topicName.get(id) ?? "Unknown topic"}
                          </Badge>
                        ))
                      )}
                    </div>
                    <div className="flex gap-1 sm:col-span-2 lg:col-span-1 lg:justify-end">
                      <Button variant="ghost" className="h-8 px-2" onClick={() => setEditing(m)} aria-label={`Edit ${m.user.firstName} ${m.user.lastName}`}>
                        <Pencil className="size-4" aria-hidden />
                        <span className="lg:sr-only">Edit</span>
                      </Button>
                      <Button
                        variant="ghost"
                        className="h-8 px-2 text-danger"
                        onClick={() => setRemoving(m)}
                        aria-label={`Remove ${m.user.firstName} ${m.user.lastName}`}
                      >
                        <UserMinus className="size-4" aria-hidden />
                        <span className="lg:sr-only">Remove</span>
                      </Button>
                    </div>
                  </li>
                );
              })}
            </ul>
          </>
        )}
      </CardBody>
      {editing && <MemberDialog member={editing} topics={s.topics} onClose={() => setEditing(null)} />}
      <ConfirmDialog
        open={!!removing}
        onClose={() => {
          setRemoving(null);
          remove.reset();
        }}
        onConfirm={() => removing && remove.mutate(removing.user.id)}
        title="Remove from committee?"
        confirmLabel="Remove"
        danger
        loading={remove.isPending}
      >
        {remove.error && <Alert kind="error">{friendlyError(remove.error)}</Alert>}
        <p>
          Remove{" "}
          <strong>
            {removing?.user.firstName} {removing?.user.lastName}
          </strong>{" "}
          from the committee? They lose access to this conference's committee pages. Their account is not affected.
        </p>
      </ConfirmDialog>
    </Card>
  );
}

function MemberDialog({ member, topics, onClose }: { member: Member; topics: Schemas["ConfTopic"][]; onClose: () => void }) {
  const [error, setError] = useState<string | null>(null);
  const [roles, setRoles] = useState<ConfRole[]>(member.roles);
  const [max, setMax] = useState(member.maxReviews == null ? "" : String(member.maxReviews));
  const [topicIds, setTopicIds] = useState<string[]>(member.topicIds);
  const update = useMemberUpdate(setError);
  const maxInvalid = max !== "" && !/^\d+$/.test(max);

  const save = () => {
    if (roles.length === 0) return setError("Choose at least one role.");
    if (maxInvalid) return;
    update.mutate({ userId: member.user.id, body: { roles, maxReviews: max === "" ? null : Number(max), topicIds } }, { onSuccess: onClose });
  };

  return (
    <Dialog
      open
      onClose={onClose}
      title={`${member.user.firstName} ${member.user.lastName}`}
      description={member.user.email}
      footer={
        <>
          <Button variant="secondary" onClick={onClose} disabled={update.isPending}>
            Cancel
          </Button>
          <Button onClick={save} loading={update.isPending}>
            Save
          </Button>
        </>
      }
    >
      <div className="space-y-5">
        {error && <Alert kind="error">{error}</Alert>}
        <fieldset className="space-y-2">
          <legend className="mb-1 text-sm font-medium">Roles</legend>
          {(["chair", "pc"] as const).map((r) => (
            <Checkbox
              key={r}
              label={ROLE_LABELS[r]}
              checked={roles.includes(r)}
              onChange={(e) => setRoles((cur) => (e.target.checked ? [...new Set([...cur, r])] : cur.filter((x) => x !== r)))}
            />
          ))}
        </fieldset>
        <Field
          label="Maximum number of reviews"
          type="number"
          min={0}
          inputMode="numeric"
          value={max}
          onChange={(e) => setMax(e.target.value)}
          hint="Leave empty for no limit."
          error={maxInvalid ? "Enter a whole number" : undefined}
          className="max-w-xs"
        />
        <fieldset>
          <legend className="mb-2 text-sm font-medium">Expertise topics</legend>
          {topics.length === 0 ? (
            <p className="text-sm text-muted">This conference has no topics yet. Add them under Tracks & topics.</p>
          ) : (
            <div className="grid gap-2 sm:grid-cols-2">
              {topics.map((t) => (
                <Checkbox
                  key={t.id}
                  label={t.name}
                  checked={topicIds.includes(t.id)}
                  onChange={(e) => setTopicIds((cur) => (e.target.checked ? [...cur, t.id] : cur.filter((x) => x !== t.id)))}
                />
              ))}
            </div>
          )}
        </fieldset>
      </div>
    </Dialog>
  );
}

const EMAIL = /^[^\s@<>]+@[^\s@<>]+\.[^\s@<>]+$/;

/** Parses "Name <email>" or "email" per line. Returns valid invitees and the lines that could not be read. */
export function parseInvitees(text: string) {
  const invitees: { name: string; email: string }[] = [];
  const invalid: string[] = [];
  const seen = new Set<string>();
  for (const raw of text.split(/\r?\n/)) {
    const line = raw.trim().replace(/[,;]$/, "");
    if (!line) continue;
    const m = /^(.*?)\s*<([^<>]+)>$/.exec(line);
    const name = (m ? m[1] : "").replace(/^["']|["']$/g, "").trim();
    const email = (m ? m[2] : line).trim();
    if (!EMAIL.test(email)) {
      invalid.push(raw.trim());
      continue;
    }
    const key = email.toLowerCase();
    if (seen.has(key)) continue;
    seen.add(key);
    invitees.push({ name, email });
  }
  return { invitees, invalid };
}

function InvitePanel() {
  const slug = useManagedSlug();
  const qc = useQueryClient();
  const [text, setText] = useState("");
  const [role, setRole] = useState<ConfRole>("pc");
  const [message, setMessage] = useState("");
  const [localError, setLocalError] = useState<string | null>(null);
  const invite = useMutation({
    mutationFn: (body: Schemas["ConfInviteInput"]) => call(client.POST("/api/conferences/{slug}/invitations", { params: { path: { slug } }, body })),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: keys.committee(slug) });
      setText("");
    },
  });
  const parsed = parseInvitees(text);

  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    setLocalError(null);
    if (parsed.invalid.length) return setLocalError(`These lines are not valid: ${parsed.invalid.join(", ")}`);
    if (parsed.invitees.length === 0) return setLocalError("Enter at least one email address.");
    if (parsed.invitees.length > 200) return setLocalError("You can invite at most 200 people at once.");
    invite.mutate({ invitees: parsed.invitees, role, message: message.trim() });
  };

  const res = invite.data;
  return (
    <Card>
      <CardBody>
        <SectionHeading title="Invite people" description="Each person gets an email with a personal link to join. People who are already members or have a pending invitation are skipped." />
        <form onSubmit={submit} noValidate className="space-y-4">
          {res && (
            <Alert kind={res.invited.length ? "success" : "info"}>
              <p>
                {res.invited.length === 0 ? "No invitations were sent." : `${res.invited.length} ${res.invited.length === 1 ? "invitation" : "invitations"} sent.`}
              </p>
              {res.skipped.length > 0 && (
                <>
                  <p className="mt-1">Skipped:</p>
                  <ul className="mt-0.5 list-disc pl-5">
                    {res.skipped.map((s) => (
                      <li key={s.email} className="break-all">
                        {s.email} — {s.reason}
                      </li>
                    ))}
                  </ul>
                </>
              )}
            </Alert>
          )}
          {invite.error && <Alert kind="error">{friendlyError(invite.error)}</Alert>}
          <TextareaField
            label="Invitees"
            required
            rows={5}
            value={text}
            onChange={(e) => setText(e.target.value)}
            placeholder={"Jane Doe <jane@example.edu>\njohn.roe@example.org"}
            hint={
              parsed.invitees.length > 0
                ? `${parsed.invitees.length} ${parsed.invitees.length === 1 ? "person" : "people"} recognised${parsed.invalid.length ? `, ${parsed.invalid.length} invalid ${parsed.invalid.length === 1 ? "line" : "lines"}` : ""}.`
                : "One per line: “Name <email>” or just the email address."
            }
            error={localError ?? undefined}
          />
          <SelectField label="Role" value={role} onChange={(e) => setRole(e.target.value as ConfRole)} className="sm:max-w-xs">
            <option value="pc">PC member</option>
            <option value="chair">Chair</option>
          </SelectField>
          <TextareaField
            label="Personal message"
            rows={3}
            value={message}
            onChange={(e) => setMessage(e.target.value)}
            hint="Optional. Added to the invitation email."
          />
          <div className="flex justify-end">
            <Button type="submit" loading={invite.isPending}>
              <MailPlus className="size-4" aria-hidden /> Send invitations
            </Button>
          </div>
        </form>
      </CardBody>
    </Card>
  );
}

const invTone: Record<Invitation["status"], BadgeTone> = { pending: "accent", accepted: "success", declined: "danger", revoked: "neutral" };
const invLabel: Record<Invitation["status"], string> = { pending: "Pending", accepted: "Accepted", declined: "Declined", revoked: "Revoked" };

function InvitationsSection({ invitations }: { invitations: Invitation[] }) {
  const slug = useManagedSlug();
  const qc = useQueryClient();
  const [notice, setNotice] = useState<{ kind: "success" | "error"; text: string } | null>(null);
  const [revoking, setRevoking] = useState<Invitation | null>(null);
  const resend = useMutation({
    mutationFn: (inv: Invitation) =>
      call(client.POST("/api/conferences/{slug}/invitations/{invitationId}/resend", { params: { path: { slug, invitationId: inv.id } } })),
    onSuccess: (_d, inv) => setNotice({ kind: "success", text: `Invitation re-sent to ${inv.email}. The previous link no longer works.` }),
    onError: (e) => setNotice({ kind: "error", text: friendlyError(e) }),
  });
  const revoke = useMutation({
    mutationFn: (inv: Invitation) =>
      call(client.DELETE("/api/conferences/{slug}/invitations/{invitationId}", { params: { path: { slug, invitationId: inv.id } } })),
    onSuccess: (_d, inv) => {
      qc.invalidateQueries({ queryKey: keys.committee(slug) });
      setNotice({ kind: "success", text: `Invitation for ${inv.email} revoked.` });
      setRevoking(null);
    },
  });
  const sorted = [...invitations].sort(
    (a, b) => Number(b.status === "pending") - Number(a.status === "pending") || b.createdAt.localeCompare(a.createdAt),
  );

  return (
    <Card>
      <CardBody>
        <SectionHeading title="Invitations" />
        {notice && (
          <Alert kind={notice.kind} className="mb-4">
            {notice.text}
          </Alert>
        )}
        {sorted.length === 0 ? (
          <p className="text-sm text-muted">No invitations sent yet.</p>
        ) : (
          <ul className="divide-y divide-line">
            {sorted.map((inv) => (
              <li key={inv.id} className="flex flex-wrap items-center gap-x-4 gap-y-2 py-3">
                <div className="min-w-0 flex-1 basis-56">
                  <p className="truncate font-medium">{inv.name || inv.email}</p>
                  {inv.name && <p className="truncate text-sm text-muted">{inv.email}</p>}
                  <p className="text-xs text-muted">
                    {ROLE_LABELS[inv.role]} · invited {formatTimestamp(inv.createdAt)}
                    {inv.respondedAt && ` · responded ${formatTimestamp(inv.respondedAt)}`}
                  </p>
                </div>
                <Badge tone={invTone[inv.status]}>{invLabel[inv.status]}</Badge>
                {inv.status === "pending" && (
                  <div className="flex gap-1">
                    <Button
                      variant="ghost"
                      className="h-8 px-2"
                      onClick={() => resend.mutate(inv)}
                      loading={resend.isPending && resend.variables?.id === inv.id}
                    >
                      <RotateCw className="size-4" aria-hidden /> Resend
                    </Button>
                    <Button variant="ghost" className="h-8 px-2 text-danger" onClick={() => setRevoking(inv)}>
                      <Trash2 className="size-4" aria-hidden /> Revoke
                    </Button>
                  </div>
                )}
              </li>
            ))}
          </ul>
        )}
      </CardBody>
      <ConfirmDialog
        open={!!revoking}
        onClose={() => {
          setRevoking(null);
          revoke.reset();
        }}
        onConfirm={() => revoking && revoke.mutate(revoking)}
        title="Revoke invitation?"
        confirmLabel="Revoke"
        danger
        loading={revoke.isPending}
      >
        {revoke.error && <Alert kind="error">{friendlyError(revoke.error)}</Alert>}
        <p>
          The invitation link sent to <strong>{revoking?.email}</strong> will stop working.
        </p>
      </ConfirmDialog>
    </Card>
  );
}

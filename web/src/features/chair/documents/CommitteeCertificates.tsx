import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Award } from "lucide-react";
import { call, client, type Schemas } from "@/lib/api";
import { formatTimestamp } from "@/lib/dates";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { PageSpinner } from "@/components/ui/spinner";
import { committeeQuery } from "@/features/conference/queries";
import { docKeys, errorText, issuedQuery } from "./api";

type Result = Schemas["DocCommitteeIssueResult"];
type Toast = (message: string, tone?: "success" | "error") => void;

const roleLabel = (roles: string[]) => (roles.includes("chair") ? "Program Committee Chair" : "Program Committee Member");

/** Issue certificates to the program committee (chairs and PC members). Shown under the committee certificate template. */
export function CommitteeCertificates({ slug, toast }: { slug: string; toast: Toast }) {
  const qc = useQueryClient();
  const members = useQuery(committeeQuery(slug));
  const issued = useQuery(issuedQuery(slug, "committee_certificate"));
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [sendEmail, setSendEmail] = useState(true);
  const [result, setResult] = useState<Result | null>(null);

  const latest = useMemo(() => {
    const m = new Map<string, Schemas["DocIssued"]>();
    for (const d of issued.data ?? []) if (d.userId && !d.revoked && !m.has(d.userId)) m.set(d.userId, d); // newest first
    return m;
  }, [issued.data]);

  const issue = useMutation({
    mutationFn: (userIds: string[]) =>
      call(client.POST("/api/conferences/{slug}/documents/committee-certificates", { params: { path: { slug } }, body: { userIds, sendEmail } })),
    onSuccess: (r) => {
      setResult(r);
      setSelected(new Set());
      void qc.invalidateQueries({ queryKey: docKeys.all(slug) });
      toast(`${r.issued} committee ${r.issued === 1 ? "certificate" : "certificates"} issued.`);
    },
    onError: (e) => toast(errorText(e), "error"),
  });

  if (members.isPending || issued.isPending) return <PageSpinner />;
  if (members.isError || issued.isError) return <Alert kind="error">{errorText(members.error ?? issued.error)}</Alert>;

  const list = [...members.data.members].sort((a, b) =>
    `${a.user.lastName} ${a.user.firstName}`.localeCompare(`${b.user.lastName} ${b.user.firstName}`),
  );
  const toggle = (id: string) =>
    setSelected((s) => {
      const n = new Set(s);
      if (n.has(id)) n.delete(id);
      else n.add(id);
      return n;
    });
  const allSelected = list.length > 0 && list.every((m) => selected.has(m.user.id));

  return (
    <Card className="flex flex-col gap-4 p-5">
      <div className="flex items-start gap-3">
        <span className="grid size-9 shrink-0 place-items-center rounded-full bg-brand-soft text-brand">
          <Award className="size-5" aria-hidden />
        </span>
        <div>
          <h3 className="text-lg font-semibold">Issue to the committee</h3>
          <p className="mt-0.5 text-sm text-muted">
            One certificate per committee member. The role on it follows the membership: Program Committee Chair for chairs, Program Committee Member for everyone else.
            Re-issuing revokes the member&rsquo;s previous certificate.
          </p>
        </div>
      </div>

      {list.length === 0 ? (
        <p className="py-4 text-center text-sm text-muted">The committee has no members yet.</p>
      ) : (
        <div className="overflow-x-auto rounded-lg border border-line">
          <table className="w-full text-sm">
            <thead className="border-b border-line bg-paper/60 text-left text-xs uppercase tracking-wide text-muted">
              <tr>
                <th className="w-10 px-3 py-2.5">
                  <input
                    type="checkbox"
                    aria-label="Select all members"
                    checked={allSelected}
                    onChange={() => setSelected(allSelected ? new Set() : new Set(list.map((m) => m.user.id)))}
                  />
                </th>
                <th className="px-3 py-2.5 font-medium">Member</th>
                <th className="px-3 py-2.5 font-medium">Role</th>
                <th className="px-3 py-2.5 font-medium">Certificate</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-line">
              {list.map((m) => {
                const d = latest.get(m.user.id);
                return (
                  <tr key={m.user.id}>
                    <td className="px-3 py-2.5">
                      <input
                        type="checkbox"
                        aria-label={`Select ${m.user.firstName} ${m.user.lastName}`}
                        checked={selected.has(m.user.id)}
                        onChange={() => toggle(m.user.id)}
                      />
                    </td>
                    <td className="px-3 py-2.5">
                      <div className="font-medium text-ink">
                        {m.user.firstName} {m.user.lastName}
                      </div>
                      <div className="text-xs text-muted">{m.user.email}</div>
                    </td>
                    <td className="whitespace-nowrap px-3 py-2.5">{roleLabel(m.roles)}</td>
                    <td className="whitespace-nowrap px-3 py-2.5">
                      {d ? (
                        <span className="flex items-center gap-2">
                          <Badge tone="success">Issued</Badge>
                          <span className="text-xs text-muted">
                            {formatTimestamp(d.issuedAt)}
                            {d.emailedAt ? " · emailed" : ""}
                          </span>
                        </span>
                      ) : (
                        <span className="text-muted">Not issued</span>
                      )}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}

      <Checkbox
        label="Send by email"
        description="Each member gets an email with the PDF and a verification link."
        checked={sendEmail}
        onChange={(e) => setSendEmail(e.target.checked)}
      />
      <div className="flex flex-wrap gap-2">
        <Button variant="secondary" disabled={selected.size === 0 || issue.isPending} onClick={() => issue.mutate([...selected])}>
          Issue for selected{selected.size > 0 && ` (${selected.size})`}
        </Button>
        <Button disabled={list.length === 0 || issue.isPending} loading={issue.isPending} onClick={() => issue.mutate([])}>
          Issue for the whole committee ({list.length})
        </Button>
      </div>
      {result && result.skipped.length > 0 && (
        <Alert kind="info">
          <ul className="list-disc pl-4">
            {result.skipped.map((s) => (
              <li key={s.userId}>
                {s.name || "Unknown member"}: {s.reason}
              </li>
            ))}
          </ul>
        </Alert>
      )}
    </Card>
  );
}

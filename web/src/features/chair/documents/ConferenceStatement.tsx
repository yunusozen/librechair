import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ExternalLink, FileCheck, Link2 } from "lucide-react";
import { call, client } from "@/lib/api";
import { formatTimestamp } from "@/lib/dates";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { ConfirmDialog } from "@/components/ui/dialog";
import { buttonClass } from "@/components/ui/link-button";
import { PageSpinner } from "@/components/ui/spinner";
import { docKeys, errorText, issuedQuery } from "./api";
import { copyText } from "./editor-helpers";

type Toast = (message: string, tone?: "success" | "error") => void;

/** Publish the conference statement and share its link. Shown above the statement template. */
export function ConferenceStatement({ slug, toast }: { slug: string; toast: Toast }) {
  const qc = useQueryClient();
  const issued = useQuery(issuedQuery(slug, "conference_statement"));
  const [confirm, setConfirm] = useState(false);
  const current = issued.data?.find((d) => !d.revoked);

  const publish = useMutation({
    mutationFn: () => call(client.POST("/api/conferences/{slug}/documents/statement", { params: { path: { slug } } })),
    onSuccess: () => {
      setConfirm(false);
      void qc.invalidateQueries({ queryKey: docKeys.all(slug) });
      toast("Conference statement published.");
    },
    onError: (e) => {
      setConfirm(false);
      toast(errorText(e), "error");
    },
  });
  const copy = async (url: string) => {
    const ok = await copyText(url);
    toast(ok ? "Link copied." : "Could not copy the link.", ok ? "success" : "error");
  };

  if (issued.isPending) return <PageSpinner />;
  if (issued.isError) return <Alert kind="error">{errorText(issued.error)}</Alert>;

  return (
    <Card className="flex flex-col gap-4 p-5">
      <div className="flex items-start gap-3">
        <span className="grid size-9 shrink-0 place-items-center rounded-full bg-brand-soft text-brand">
          <FileCheck className="size-5" aria-hidden />
        </span>
        <div>
          <h3 className="text-lg font-semibold">Publish the statement</h3>
          <p className="mt-0.5 text-sm text-muted">
            One letter about the whole conference, for participants and committee members who need it for their institution. Edit and
            preview the draft below, save it, then publish. Figures are fixed at the time of publishing. Nothing is emailed: share the link.
          </p>
        </div>
      </div>

      {current && (
        <div className="space-y-2 rounded-lg border border-line p-3 text-sm">
          <p className="text-muted">Published {formatTimestamp(current.issuedAt)}</p>
          <p className="break-all font-mono text-xs">{current.verifyUrl}</p>
          <div className="flex flex-wrap gap-2">
            <Button type="button" variant="secondary" onClick={() => void copy(current.verifyUrl)}>
              <Link2 className="size-4" aria-hidden /> Copy link
            </Button>
            <a href={current.publicUrl} target="_blank" rel="noreferrer" className={buttonClass("secondary")}>
              <ExternalLink className="size-4" aria-hidden /> Open PDF
            </a>
          </div>
        </div>
      )}

      <div>
        <Button loading={publish.isPending} onClick={() => (current ? setConfirm(true) : publish.mutate())}>
          {current ? "Publish a new version" : "Publish statement"}
        </Button>
      </div>

      <ConfirmDialog
        open={confirm}
        onClose={() => setConfirm(false)}
        onConfirm={() => publish.mutate()}
        loading={publish.isPending}
        danger
        title="Replace the published statement?"
        confirmLabel="Publish new version"
      >
        <p>The current statement is revoked: copies already shared will show as revoked, and its link stops serving the PDF.</p>
      </ConfirmDialog>
    </Card>
  );
}

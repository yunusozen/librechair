import { Link } from "@tanstack/react-router";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft } from "lucide-react";
import { call, client } from "@/lib/api";
import { formatInstant } from "@/lib/dates";
import { Alert } from "@/components/ui/alert";
import { PageHeader } from "@/components/ui/page-header";
import { PageSpinner } from "@/components/ui/spinner";
import { QueryError } from "@/features/conference/components";
import { detailToInput, subKeys, submissionQuery, submissionSettingsQuery } from "./api";
import { setFlash, subPaths, useGo, useRouteParam } from "./nav";
import { SubmissionForm } from "./SubmissionForm";

/** /submissions/$submissionId/edit */
export function EditSubmissionPage() {
  const id = useRouteParam("submissionId");
  const qc = useQueryClient();
  const go = useGo();
  const q = useQuery(submissionQuery(id));
  const settings = useQuery({ ...submissionSettingsQuery(q.data?.conferenceSlug ?? ""), enabled: !!q.data });

  if (q.isPending || (q.isSuccess && settings.isPending)) return <PageSpinner />;
  if (q.isError || settings.isError)
    return (
      <div className="mx-auto max-w-3xl">
        <QueryError error={q.error ?? settings.error} notFound="This submission does not exist or you do not have access to it." />
      </div>
    );

  const d = q.data;
  const back = (
    <Link to={subPaths.detail(d.id)} className="inline-flex items-center gap-1 text-sm font-medium text-brand hover:underline">
      <ArrowLeft className="size-4" aria-hidden /> Back to submission #{d.number}
    </Link>
  );

  if (!d.permissions.canEdit) {
    return (
      <div className="mx-auto max-w-3xl space-y-4">
        {back}
        <Alert kind="info">This submission can no longer be edited.</Alert>
      </div>
    );
  }

  return (
    <div className="mx-auto max-w-3xl space-y-6">
      {back}
      <PageHeader
        eyebrow={`${d.conferenceAcronym} · #${d.number}`}
        title="Edit submission"
        description={
          <>
            Update the metadata and authors. Files are managed on the submission page.
            {d.submissionDeadline && <span className="mt-1 block text-sm">You can edit until {formatInstant(d.submissionDeadline, d.timezone)}.</span>}
          </>
        }
      />
      <SubmissionForm
        settings={settings.data!}
        initial={detailToInput(d)}
        withFile={false}
        submitLabel="Save changes"
        cancelTo={subPaths.detail(d.id)}
        onSubmit={async (input) => {
          const updated = await call(client.PUT("/api/submissions/{submissionId}", { params: { path: { submissionId: d.id } }, body: input }));
          qc.setQueryData(subKeys.detail(d.id), updated);
          qc.invalidateQueries({ queryKey: subKeys.mine });
          qc.invalidateQueries({ queryKey: subKeys.conference(d.conferenceSlug) });
          setFlash(d.id, "Changes saved.");
          go(subPaths.detail(d.id));
        }}
      />
    </div>
  );
}

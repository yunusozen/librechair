import { useState, type ReactNode } from "react";
import { Link, useParams } from "@tanstack/react-router";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useForm } from "react-hook-form";
import { ArrowLeft, CheckCircle2 } from "lucide-react";
import { call, client, type Schemas } from "@/lib/api";
import { applyServerErrors } from "@/lib/forms";
import { formatDay, formatTimestamp } from "@/lib/dates";
import { SLUG_PATTERN, slugify } from "@/lib/slug";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardBody } from "@/components/ui/card";
import { Dialog } from "@/components/ui/dialog";
import { Field } from "@/components/ui/field";
import { SelectField } from "@/components/ui/select";
import { TextareaField } from "@/components/ui/textarea";
import { PageHeader } from "@/components/ui/page-header";
import { PageSpinner } from "@/components/ui/spinner";
import { PlainText, QueryError } from "@/features/conference/components";
import { keys } from "@/features/conference/queries";
import { requestLabel, requestTone } from "./RequestsListPage";

type Req = Schemas["ConfRequest"];

export function RequestDetailPage() {
  const { requestId } = useParams({ from: "/admin/requests/$requestId" });
  const [dialog, setDialog] = useState<"approve" | "reject" | null>(null);
  const [created, setCreated] = useState<Schemas["ConfSummary"] | null>(null);
  const q = useQuery({
    queryKey: [...keys.adminRequests, "detail", requestId],
    queryFn: () => call(client.GET("/api/admin/conference-requests/{requestId}", { params: { path: { requestId } } })),
    retry: false,
  });

  const back = (
    <Link to="/admin/requests" search={{ status: "pending" }} className="inline-flex items-center gap-1 text-sm text-brand hover:underline">
      <ArrowLeft className="size-4" /> All requests
    </Link>
  );

  if (q.isPending) return <PageSpinner />;
  if (q.isError)
    return (
      <div className="space-y-4">
        {back}
        <QueryError error={q.error} notFound="This request does not exist." />
      </div>
    );

  const r = q.data;
  const slug = created?.slug ?? r.conferenceSlug;

  return (
    <div className="space-y-6">
      {back}
      <PageHeader
        eyebrow={`Request · ${r.acronym}`}
        title={r.name}
        description={<Badge tone={requestTone[r.status]}>{requestLabel[r.status]}</Badge>}
        actions={
          r.status === "pending" && (
            <>
              <Button variant="secondary" onClick={() => setDialog("reject")}>
                Reject
              </Button>
              <Button onClick={() => setDialog("approve")}>Approve</Button>
            </>
          )
        }
      />

      {created && (
        <Alert kind="success">
          The conference <strong>{created.acronym}</strong> was created as a draft and the requester is now its chair. They have been notified by email.
        </Alert>
      )}
      {r.status === "approved" && slug && (
        <p className="text-sm">
          <Link to="/conferences/$slug/manage" params={{ slug }} className="inline-flex items-center gap-1 font-medium text-brand hover:underline">
            <CheckCircle2 className="size-4" /> Open the conference manage page ({slug})
          </Link>
        </p>
      )}
      {r.status !== "pending" && (r.adminNote || r.reviewedAt) && (
        <Card>
          <CardBody className="space-y-1 text-sm">
            <p className="font-medium">Decision {r.reviewedAt && <span className="font-normal text-muted">· {formatTimestamp(r.reviewedAt)}</span>}</p>
            {r.adminNote ? <PlainText text={r.adminNote} className="text-muted" /> : <p className="text-muted">No note.</p>}
          </CardBody>
        </Card>
      )}

      <div className="grid gap-6 lg:grid-cols-[1fr_18rem]">
        <Card>
          <CardBody>
            <dl className="grid gap-x-6 gap-y-4 sm:grid-cols-2">
              <Item label="Acronym">{r.acronym}</Item>
              <Item label="Series">{r.seriesName || <span className="text-muted">One-off event</span>}</Item>
              <Item label="Organising institution">{r.organizerInstitution}</Item>
              <Item label="Website">
                {r.website ? (
                  <a href={r.website} target="_blank" rel="noreferrer" className="break-all text-brand hover:underline">
                    {r.website}
                  </a>
                ) : (
                  "—"
                )}
              </Item>
              <Item label="Dates">
                {formatDay(r.startDate)} – {formatDay(r.endDate)}
              </Item>
              <Item label="Location">{r.location}</Item>
              <Item label="Expected submissions">{r.expectedSubmissions ?? "—"}</Item>
              <Item label="Submitted">{formatTimestamp(r.createdAt)}</Item>
              <Item label="Description" wide>
                <PlainText text={r.description} />
              </Item>
              <Item label="Organising committee" wide>
                <PlainText text={r.committee} />
              </Item>
            </dl>
          </CardBody>
        </Card>
        <Card className="self-start">
          <CardBody className="space-y-1 text-sm">
            <h2 className="mb-2 text-lg font-semibold">Requester</h2>
            <p className="font-medium">
              {[r.requestedBy.title, r.requestedBy.firstName, r.requestedBy.lastName].filter(Boolean).join(" ")}
            </p>
            {r.requestedBy.affiliation && <p className="text-muted">{r.requestedBy.affiliation}</p>}
            <a href={`mailto:${r.requestedBy.email}`} className="block break-all text-brand hover:underline">
              {r.requestedBy.email}
            </a>
          </CardBody>
        </Card>
      </div>

      <ApproveDialog open={dialog === "approve"} request={r} onClose={() => setDialog(null)} onDone={setCreated} />
      <RejectDialog open={dialog === "reject"} request={r} onClose={() => setDialog(null)} />
    </div>
  );
}

function Item({ label, children, wide }: { label: string; children: ReactNode; wide?: boolean }) {
  return (
    <div className={wide ? "sm:col-span-2" : undefined}>
      <dt className="text-xs font-medium uppercase tracking-wide text-muted">{label}</dt>
      <dd className="mt-1 break-words text-sm">{children}</dd>
    </div>
  );
}

type ApproveForm = { slug: string; seriesMode: "none" | "existing" | "new"; seriesId: string; newSeriesName: string; note: string };

function ApproveDialog({ open, request, onClose, onDone }: { open: boolean; request: Req; onClose: () => void; onDone: (c: Schemas["ConfSummary"]) => void }) {
  const qc = useQueryClient();
  const [error, setError] = useState<string | null>(null);
  const series = useQuery({
    queryKey: keys.adminSeries,
    queryFn: () => call(client.GET("/api/admin/series")),
    enabled: open,
  });
  const matching = series.data?.find((s) => request.seriesName && s.name.toLowerCase() === request.seriesName.toLowerCase());
  const { register, handleSubmit, watch, setError: setFieldError, formState, reset } = useForm<ApproveForm>({
    values: {
      slug: slugify(request.acronym),
      seriesMode: matching ? "existing" : request.seriesName ? "new" : "none",
      seriesId: matching?.id ?? "",
      newSeriesName: request.seriesName,
      note: "",
    },
    resetOptions: { keepDirtyValues: true },
  });
  const mode = watch("seriesMode");
  const e = formState.errors;

  const onSubmit = async (v: ApproveForm) => {
    setError(null);
    if (v.seriesMode === "existing" && !v.seriesId) return setFieldError("seriesId", { message: "Choose a series" });
    if (v.seriesMode === "new" && !v.newSeriesName.trim()) return setFieldError("newSeriesName", { message: "Enter a series name" });
    try {
      const conf = await call(
        client.POST("/api/admin/conference-requests/{requestId}/approve", {
          params: { path: { requestId: request.id } },
          body: {
            slug: v.slug.trim(),
            seriesId: v.seriesMode === "existing" ? v.seriesId : null,
            newSeriesName: v.seriesMode === "new" ? v.newSeriesName.trim() : null,
            note: v.note.trim(),
          },
        }),
      );
      qc.invalidateQueries({ queryKey: keys.adminRequests });
      qc.invalidateQueries({ queryKey: keys.adminSeries });
      onDone(conf);
      reset();
      onClose();
    } catch (err) {
      setError(applyServerErrors(err, setFieldError));
    }
  };

  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={`Approve ${request.acronym}`}
      description="Creates the conference as a draft, makes the requester its chair and emails them."
      footer={
        <>
          <Button variant="secondary" onClick={onClose} disabled={formState.isSubmitting}>
            Cancel
          </Button>
          <Button type="submit" form="approve-form" loading={formState.isSubmitting}>
            Approve and create
          </Button>
        </>
      }
    >
      <form id="approve-form" onSubmit={handleSubmit(onSubmit)} noValidate className="space-y-4">
        {error && <Alert kind="error">{error}</Alert>}
        <Field
          label="URL name (slug)"
          required
          hint={`Lowercase letters, digits and dashes. Public page: /conferences/${watch("slug") || "…"}`}
          error={e.slug?.message}
          {...register("slug", {
            required: "Required",
            pattern: { value: SLUG_PATTERN, message: "Use lowercase letters, digits and single dashes only" },
          })}
        />
        <fieldset className="space-y-2">
          <legend className="text-sm font-medium">Series</legend>
          {(
            [
              ["none", "No series (one-off event)"],
              ["existing", "Add to an existing series"],
              ["new", "Create a new series"],
            ] as const
          ).map(([value, label]) => (
            <label key={value} className="flex items-center gap-2 text-sm">
              <input type="radio" value={value} className="accent-brand" {...register("seriesMode")} />
              {label}
            </label>
          ))}
        </fieldset>
        {mode === "existing" && (
          <SelectField label="Existing series" error={e.seriesId?.message} disabled={series.isPending} {...register("seriesId")}>
            <option value="">{series.isPending ? "Loading…" : series.data?.length ? "Choose a series" : "No series yet"}</option>
            {series.data?.map((s) => (
              <option key={s.id} value={s.id}>
                {s.name} ({s.editionCount} {s.editionCount === 1 ? "edition" : "editions"})
              </option>
            ))}
          </SelectField>
        )}
        {mode === "new" && <Field label="New series name" error={e.newSeriesName?.message} {...register("newSeriesName")} />}
        <TextareaField label="Note to the requester" rows={3} hint="Optional. Included in the approval email." error={e.note?.message} {...register("note")} />
      </form>
    </Dialog>
  );
}

function RejectDialog({ open, request, onClose }: { open: boolean; request: Req; onClose: () => void }) {
  const qc = useQueryClient();
  const [note, setNote] = useState("");
  const [touched, setTouched] = useState(false);
  const m = useMutation({
    mutationFn: () =>
      call(client.POST("/api/admin/conference-requests/{requestId}/reject", { params: { path: { requestId: request.id } }, body: { note: note.trim() } })),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: keys.adminRequests });
      onClose();
    },
  });
  const invalid = touched && !note.trim();
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={`Reject ${request.acronym}`}
      description="The reason is emailed to the requester."
      footer={
        <>
          <Button variant="secondary" onClick={onClose} disabled={m.isPending}>
            Cancel
          </Button>
          <Button
            variant="danger"
            loading={m.isPending}
            onClick={() => {
              setTouched(true);
              if (note.trim()) m.mutate();
            }}
          >
            Reject request
          </Button>
        </>
      }
    >
      <div className="space-y-3">
        {m.error && <Alert kind="error">{m.error.message}</Alert>}
        <TextareaField
          label="Reason"
          required
          rows={4}
          value={note}
          onChange={(e) => setNote(e.target.value)}
          onBlur={() => setTouched(true)}
          error={invalid ? "Please give a reason" : undefined}
        />
      </div>
    </Dialog>
  );
}

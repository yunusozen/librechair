import { useState } from "react";
import { Link } from "@tanstack/react-router";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useQueryClient } from "@tanstack/react-query";
import { CheckCircle2 } from "lucide-react";
import { call, client } from "@/lib/api";
import { applyServerErrors } from "@/lib/forms";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card, CardBody } from "@/components/ui/card";
import { Field } from "@/components/ui/field";
import { TextareaField } from "@/components/ui/textarea";
import { PageHeader, SectionHeading } from "@/components/ui/page-header";
import { keys } from "./queries";

const schema = z
  .object({
    name: z.string().trim().min(1, "Required"),
    acronym: z.string().trim().min(1, "Required").max(30, "Keep it short (30 characters max)"),
    seriesName: z.string().trim(),
    organizerInstitution: z.string().trim().min(1, "Required"),
    website: z.string().trim(),
    location: z.string().trim().min(1, "Required"),
    startDate: z.string().min(1, "Required"),
    endDate: z.string().min(1, "Required"),
    expectedSubmissions: z.string().refine((v) => v === "" || (/^\d+$/.test(v) && Number(v) >= 0), "Enter a whole number"),
    description: z.string().trim().min(1, "Required"),
    committee: z.string().trim().min(1, "Required"),
  })
  .refine((v) => !v.startDate || !v.endDate || v.endDate >= v.startDate, { path: ["endDate"], message: "End date must be on or after the start date" });
type Form = z.infer<typeof schema>;

export function RequestConferencePage() {
  const qc = useQueryClient();
  const [done, setDone] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const { register, handleSubmit, setError: setFieldError, formState } = useForm<Form>({
    resolver: zodResolver(schema),
    defaultValues: { seriesName: "", website: "", expectedSubmissions: "" },
  });
  const e = formState.errors;

  const onSubmit = async (v: Form) => {
    setError(null);
    try {
      const res = await call(
        client.POST("/api/conference-requests", {
          body: { ...v, expectedSubmissions: v.expectedSubmissions === "" ? null : Number(v.expectedSubmissions) },
        }),
      );
      qc.invalidateQueries({ queryKey: keys.myRequests });
      setDone(res.acronym || v.acronym);
      window.scrollTo({ top: 0 });
    } catch (err) {
      setError(applyServerErrors(err, setFieldError) ?? "Please correct the highlighted fields.");
    }
  };

  if (done) {
    return (
      <div className="mx-auto max-w-xl py-10 text-center">
        <CheckCircle2 className="mx-auto size-12 text-success" aria-hidden />
        <h1 className="mt-4 text-3xl font-semibold">Request received</h1>
        <p className="mt-3 text-muted">
          Thank you. A site administrator will review your request for <strong className="text-ink">{done}</strong>. You will get an email when it is
          approved — you will then be the chair of the new conference and can set it up.
        </p>
        <Link to="/" className="mt-6 inline-block font-medium text-brand hover:underline">
          Back to home
        </Link>
      </div>
    );
  }

  return (
    <div className="mx-auto max-w-3xl space-y-6">
      <PageHeader
        title="Request a new conference"
        description="Tell us about the conference you want to host. A site administrator reviews each request; once approved, you become its chair and can configure the call for papers, committee and deadlines."
      />
      <form onSubmit={handleSubmit(onSubmit)} noValidate className="space-y-6">
        {error && <Alert kind="error">{error}</Alert>}

        <Card>
          <CardBody className="space-y-4">
            <SectionHeading title="Conference" />
            <Field label="Full name" required placeholder="International Conference on Artificial Intelligence 2027" error={e.name?.message} {...register("name")} />
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label="Acronym" required placeholder="ICAI 2027" error={e.acronym?.message} {...register("acronym")} />
              <Field
                label="Series name"
                placeholder="International Conference on Artificial Intelligence"
                hint="For recurring conferences. Leave empty for a one-off event."
                error={e.seriesName?.message}
                {...register("seriesName")}
              />
            </div>
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label="Organising institution" required error={e.organizerInstitution?.message} {...register("organizerInstitution")} />
              <Field label="Website" type="url" placeholder="https://" error={e.website?.message} {...register("website")} />
            </div>
          </CardBody>
        </Card>

        <Card>
          <CardBody className="space-y-4">
            <SectionHeading title="Dates & place" />
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label="Start date" type="date" required error={e.startDate?.message} {...register("startDate")} />
              <Field label="End date" type="date" required error={e.endDate?.message} {...register("endDate")} />
            </div>
            <Field label="Location" required placeholder="City, country — or “Online”" error={e.location?.message} {...register("location")} />
          </CardBody>
        </Card>

        <Card>
          <CardBody className="space-y-4">
            <SectionHeading title="Scope" />
            <TextareaField
              label="Description"
              required
              rows={6}
              hint="Aims, topics and audience. You can refine the full call for papers after approval."
              error={e.description?.message}
              {...register("description")}
            />
            <Field
              label="Expected number of submissions"
              type="number"
              inputMode="numeric"
              min={0}
              className="sm:max-w-xs"
              error={e.expectedSubmissions?.message}
              {...register("expectedSubmissions")}
            />
          </CardBody>
        </Card>

        <Card>
          <CardBody className="space-y-4">
            <SectionHeading title="Organising committee" />
            <TextareaField
              label="Committee members"
              required
              rows={5}
              placeholder={"Prof. Dr. Jane Doe, Example University — General chair\nDr. John Roe, Sample Institute — Program chair"}
              hint="One person per line, with affiliation and role."
              error={e.committee?.message}
              {...register("committee")}
            />
          </CardBody>
        </Card>

        <div className="flex flex-wrap items-center justify-end gap-3">
          <Link to="/" className="text-sm text-muted hover:text-ink">
            Cancel
          </Link>
          <Button type="submit" loading={formState.isSubmitting}>
            Send request
          </Button>
        </div>
      </form>
    </div>
  );
}

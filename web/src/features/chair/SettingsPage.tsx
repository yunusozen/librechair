import { useMemo, useState, type ReactNode } from "react";
import { useForm } from "react-hook-form";
import { useQueryClient } from "@tanstack/react-query";
import { Sparkles } from "lucide-react";
import { call, client, type Schemas } from "@/lib/api";
import { applyServerErrors } from "@/lib/forms";
import { dayOrNull, isoToLocalInput, localInputToIso, timeZoneOptions } from "@/lib/dates";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card, CardBody } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Field } from "@/components/ui/field";
import { SelectField } from "@/components/ui/select";
import { TextareaField } from "@/components/ui/textarea";
import { SectionHeading } from "@/components/ui/page-header";
import { keys } from "@/features/conference/queries";
import { useManaged, useManagedSlug } from "./ManageLayout";

type Input = Schemas["ConfSettingsInput"];
type Form = Omit<Input, "status" | "startDate" | "endDate" | "submissionDeadline" | "reviewDeadline" | "notificationDate" | "cameraReadyDeadline"> & {
  startDate: string;
  endDate: string;
  submissionDeadline: string;
  reviewDeadline: string;
  notificationDate: string;
  cameraReadyDeadline: string;
};

function toForm(s: Schemas["ConfSettings"]): Form {
  const tz = s.timezone || "UTC";
  return {
    name: s.name,
    acronym: s.acronym,
    description: s.description,
    website: s.website,
    location: s.location,
    contactEmail: s.contactEmail,
    organizerInstitution: s.organizerInstitution,
    startDate: s.startDate ?? "",
    endDate: s.endDate ?? "",
    submissionDeadline: isoToLocalInput(s.submissionDeadline, tz),
    reviewDeadline: isoToLocalInput(s.reviewDeadline, tz),
    notificationDate: s.notificationDate ?? "",
    cameraReadyDeadline: isoToLocalInput(s.cameraReadyDeadline, tz),
    timezone: tz,
    blindReview: s.blindReview,
    reviewersPerPaper: s.reviewersPerPaper,
    maxUploadMb: s.maxUploadMb,
    allowSupplementary: s.allowSupplementary,
    authorsSeeReviews: s.authorsSeeReviews,
    pcSeeOtherReviews: s.pcSeeOtherReviews,
    biddingOpen: s.biddingOpen,
    reminderDaysBefore: s.reminderDaysBefore,
    certificateRecipients: s.certificateRecipients,
    aiEnabled: s.aiEnabled,
    aiInstructions: s.aiInstructions,
  };
}

// Status is left out on purpose: the server keeps the current phase, so saving a form that was
// opened before a phase change (another tab, another chair) cannot revert it.
function toInput(v: Form): Input {
  const tz = v.timezone;
  return {
    ...v,
    startDate: dayOrNull(v.startDate),
    endDate: dayOrNull(v.endDate),
    notificationDate: dayOrNull(v.notificationDate),
    submissionDeadline: localInputToIso(v.submissionDeadline, tz),
    reviewDeadline: localInputToIso(v.reviewDeadline, tz),
    cameraReadyDeadline: localInputToIso(v.cameraReadyDeadline, tz),
  };
}

const int = (min: number, max: number) => ({
  valueAsNumber: true as const,
  validate: (n: number) => (Number.isInteger(n) && n >= min && n <= max) || `Enter a whole number from ${min} to ${max}`,
});

export function SettingsPage() {
  const s = useManaged();
  const slug = useManagedSlug();
  const qc = useQueryClient();
  const [result, setResult] = useState<{ kind: "success" | "error"; text: string } | null>(null);
  const values = useMemo(() => toForm(s), [s]);
  const { register, handleSubmit, reset, watch, setError, formState } = useForm<Form>({ values });
  const e = formState.errors;
  const zones = useMemo(() => timeZoneOptions(s.timezone), [s.timezone]);
  const tz = watch("timezone");

  const onSubmit = async (v: Form) => {
    setResult(null);
    if (v.startDate && v.endDate && v.endDate < v.startDate) {
      setError("endDate", { message: "End date must be on or after the start date" });
      return;
    }
    try {
      const data = await call(client.PUT("/api/conferences/{slug}/settings", { params: { path: { slug } }, body: toInput(v) }));
      qc.setQueryData(keys.settings(slug), data);
      qc.invalidateQueries({ queryKey: keys.conference(slug) });
      qc.invalidateQueries({ queryKey: keys.publicList });
      qc.invalidateQueries({ queryKey: keys.mine });
      setResult({ kind: "success", text: "Settings saved." });
    } catch (err) {
      const msg = applyServerErrors(err, setError);
      setResult({ kind: "error", text: msg ?? "Some fields need attention — see the highlighted fields below." });
    }
  };

  return (
    <form onSubmit={handleSubmit(onSubmit, () => setResult({ kind: "error", text: "Some fields need attention — see the highlighted fields below." }))} noValidate className="space-y-6">
      {result && <Alert kind={result.kind}>{result.text}</Alert>}

      <Section title="General" description="Shown on the public call for papers page.">
        <Field label="Conference name" required error={e.name?.message} {...register("name", { required: "Required" })} />
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Acronym" required error={e.acronym?.message} {...register("acronym", { required: "Required" })} />
          <Field label="Location" placeholder="City, country — or “Online”" error={e.location?.message} {...register("location")} />
        </div>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Organising institution" error={e.organizerInstitution?.message} {...register("organizerInstitution")} />
          <Field label="Website" type="url" placeholder="https://" error={e.website?.message} {...register("website")} />
        </div>
        <Field label="Contact email" type="email" className="sm:max-w-md" error={e.contactEmail?.message} {...register("contactEmail")} />
        <TextareaField
          label="Call for papers"
          rows={12}
          hint="Plain text. Blank lines start new paragraphs."
          error={e.description?.message}
          {...register("description")}
        />
      </Section>

      <Section title="Dates & deadlines" description={`Deadlines are entered and shown in the conference time zone (${tz}).`}>
        <SelectField label="Time zone" className="sm:max-w-md" error={e.timezone?.message} {...register("timezone", { required: "Required" })}>
          <optgroup label="Common">
            {zones.common.map((z) => (
              <option key={z} value={z}>
                {z.replace(/_/g, " ")}
              </option>
            ))}
          </optgroup>
          {zones.all.length > 0 && (
            <optgroup label="All time zones">
              {zones.all.map((z) => (
                <option key={z} value={z}>
                  {z.replace(/_/g, " ")}
                </option>
              ))}
            </optgroup>
          )}
        </SelectField>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Conference start" type="date" error={e.startDate?.message} {...register("startDate")} />
          <Field label="Conference end" type="date" error={e.endDate?.message} {...register("endDate")} />
          <Field label="Submission deadline" type="datetime-local" hint="Authors can submit until this moment." error={e.submissionDeadline?.message} {...register("submissionDeadline")} />
          <Field label="Review deadline" type="datetime-local" error={e.reviewDeadline?.message} {...register("reviewDeadline")} />
          <Field label="Notification of acceptance" type="date" error={e.notificationDate?.message} {...register("notificationDate")} />
          <Field label="Camera-ready deadline" type="datetime-local" error={e.cameraReadyDeadline?.message} {...register("cameraReadyDeadline")} />
        </div>
      </Section>

      <Section title="Review process">
        <div className="grid gap-4 sm:grid-cols-2">
          <SelectField label="Blind review" error={e.blindReview?.message} {...register("blindReview")}>
            <option value="double">Double-blind (authors and reviewers anonymous)</option>
            <option value="single">Single-blind (reviewers anonymous)</option>
          </SelectField>
          <Field label="Reviewers per paper" type="number" min={1} max={10} error={e.reviewersPerPaper?.message} {...register("reviewersPerPaper", int(1, 10))} />
          <Field
            label="Reminder days before deadline"
            type="number"
            min={0}
            max={30}
            hint="Reviewers get an email this many days before the review deadline. 0 turns reminders off."
            error={e.reminderDaysBefore?.message}
            {...register("reminderDaysBefore", int(0, 30))}
          />
        </div>
        <div className="space-y-3 pt-1">
          <Checkbox label="Bidding open" description="PC members can bid on the papers they would like to review." {...register("biddingOpen")} />
          <Checkbox label="Authors see reviews" description="Reviews are shown to authors together with the decision." {...register("authorsSeeReviews")} />
          <Checkbox label="PC members see other reviews" description="Reviewers see the other reviews of a paper after submitting their own." {...register("pcSeeOtherReviews")} />
        </div>
      </Section>

      <Section title="Submissions">
        <Field
          label="Maximum upload size (MB)"
          type="number"
          min={1}
          max={100}
          className="sm:max-w-xs"
          error={e.maxUploadMb?.message}
          {...register("maxUploadMb", int(1, 100))}
        />
        <Checkbox label="Allow supplementary material" description="Authors may upload an additional file (data, appendix, code) with their paper." {...register("allowSupplementary")} />
      </Section>

      <Section title="AI assistance" description="Optional help for reviewers and chairs, such as review summaries and consistency checks.">
        {!s.aiAvailable && (
          <Alert kind="info">AI assistance is unavailable: the server has no AI API key configured. Ask your site administrator to set one up.</Alert>
        )}
        <Checkbox
          toggle
          disabled={!s.aiAvailable}
          label={
            <span className="inline-flex items-center gap-1.5">
              <Sparkles className="size-4 text-accent" aria-hidden /> Enable AI assistance
            </span>
          }
          description="Paper content is sent to the AI provider only for this conference and only when this is on."
          {...register("aiEnabled")}
        />
        <TextareaField
          label="Extra instructions for the AI"
          rows={4}
          disabled={!s.aiAvailable}
          hint="For example: “Focus on methodology and reproducibility.”"
          error={e.aiInstructions?.message}
          {...register("aiInstructions")}
        />
      </Section>

      <Section title="Certificates">
        <SelectField label="Who receives participation certificates" className="sm:max-w-md" error={e.certificateRecipients?.message} {...register("certificateRecipients")}>
          <option value="presenters">Presenters only</option>
          <option value="all">All authors</option>
        </SelectField>
      </Section>

      <div className="sticky bottom-0 z-10 -mx-4 border-t border-line bg-paper/95 px-4 py-3 backdrop-blur sm:mx-0 sm:rounded-t-lg sm:border-x">
        <div className="flex flex-wrap items-center justify-end gap-3">
          <span className="mr-auto text-sm text-muted" aria-live="polite">
            {formState.isDirty ? "You have unsaved changes." : "All changes saved."}
          </span>
          <Button type="button" variant="ghost" disabled={!formState.isDirty || formState.isSubmitting} onClick={() => reset(values)}>
            Discard
          </Button>
          <Button type="submit" loading={formState.isSubmitting} disabled={!formState.isDirty}>
            Save settings
          </Button>
        </div>
      </div>
    </form>
  );
}

function Section({ title, description, children }: { title: string; description?: string; children: ReactNode }) {
  return (
    <Card>
      <CardBody className="space-y-4">
        <SectionHeading title={title} description={description} />
        {children}
      </CardBody>
    </Card>
  );
}

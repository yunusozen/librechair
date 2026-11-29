import { useState } from "react";
import { useNavigate } from "@tanstack/react-router";
import { useForm } from "react-hook-form";
import { useQueryClient } from "@tanstack/react-query";
import { call, client } from "@/lib/api";
import { applyServerErrors } from "@/lib/forms";
import { addDays, addYears, daysBetween } from "@/lib/dates";
import { SLUG_PATTERN, slugify } from "@/lib/slug";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card, CardBody } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Field } from "@/components/ui/field";
import { SectionHeading } from "@/components/ui/page-header";
import { keys } from "@/features/conference/queries";
import { useManaged } from "./ManageLayout";

type Form = { name: string; acronym: string; slug: string; startDate: string; endDate: string; copyCommittee: boolean; copyTemplates: boolean };

/** Bumps every 4-digit year (19xx/20xx) in the text by one: "ICAI 2026" -> "ICAI 2027". */
function bumpYear(text: string) {
  return text.replace(/\b(19|20)(\d{2})\b/g, (y) => String(Number(y) + 1));
}

export function ClonePage() {
  const s = useManaged();
  const navigate = useNavigate();
  const qc = useQueryClient();
  const [error, setError] = useState<string | null>(null);
  const duration = s.startDate && s.endDate ? daysBetween(s.startDate, s.endDate) : null;
  const acronym = bumpYear(s.acronym);
  const { register, handleSubmit, setValue, getValues, formState, setError: setFieldError } = useForm<Form>({
    defaultValues: {
      name: bumpYear(s.name),
      acronym,
      slug: slugify(acronym) === s.slug ? `${s.slug}-next` : slugify(acronym),
      startDate: s.startDate ? addYears(s.startDate, 1) : "",
      endDate: s.endDate ? addYears(s.endDate, 1) : "",
      copyCommittee: true,
      copyTemplates: true,
    },
  });
  const e = formState.errors;
  const { dirtyFields } = formState; // read during render so react-hook-form tracks it

  const onSubmit = async (v: Form) => {
    setError(null);
    if (v.endDate < v.startDate) return setFieldError("endDate", { message: "End date must be on or after the start date" });
    try {
      const conf = await call(
        client.POST("/api/conferences/{slug}/clone", {
          params: { path: { slug: s.slug } },
          body: { ...v, name: v.name.trim(), acronym: v.acronym.trim(), slug: v.slug.trim() },
        }),
      );
      qc.invalidateQueries({ queryKey: keys.mine });
      navigate({ to: "/conferences/$slug/manage", params: { slug: conf.slug } });
    } catch (err) {
      setError(applyServerErrors(err, setFieldError));
    }
  };

  const startField = register("startDate", { required: "Required" });

  return (
    <Card>
      <CardBody>
        <SectionHeading
          title="Create the next edition"
          description="Starts a new draft conference in the same series. Settings, tracks and topics are copied; deadlines are shifted by the difference between the old and new start dates. Chairs are always copied."
        />
        <form onSubmit={handleSubmit(onSubmit)} noValidate className="space-y-4">
          {error && <Alert kind="error">{error}</Alert>}
          <Field label="Name" required error={e.name?.message} {...register("name", { validate: (v) => !!v.trim() || "Required" })} />
          <div className="grid gap-4 sm:grid-cols-2">
            <Field
              label="Acronym"
              required
              error={e.acronym?.message}
              {...register("acronym", {
                validate: (v) => !!v.trim() || "Required",
                onChange: (ev) => !dirtyFields.slug && setValue("slug", slugify(ev.target.value)),
              })}
            />
            <Field
              label="URL name (slug)"
              required
              hint="Lowercase letters, digits and dashes."
              error={e.slug?.message}
              {...register("slug", {
                required: "Required",
                pattern: { value: SLUG_PATTERN, message: "Use lowercase letters, digits and single dashes only" },
              })}
            />
          </div>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field
              label="Start date"
              type="date"
              required
              error={e.startDate?.message}
              {...startField}
              onChange={(ev) => {
                startField.onChange(ev);
                const v = ev.target.value;
                if (v && duration !== null && !dirtyFields.endDate) setValue("endDate", addDays(v, duration));
                else if (v && !getValues("endDate")) setValue("endDate", v);
              }}
            />
            <Field label="End date" type="date" required error={e.endDate?.message} {...register("endDate", { required: "Required" })} />
          </div>
          <div className="space-y-3 pt-1">
            <Checkbox label="Copy program committee" description="PC members are added to the new edition as well." {...register("copyCommittee")} />
            <Checkbox label="Copy email and document templates" {...register("copyTemplates")} />
          </div>
          <div className="flex justify-end">
            <Button type="submit" loading={formState.isSubmitting}>
              Create next edition
            </Button>
          </div>
        </form>
      </CardBody>
    </Card>
  );
}

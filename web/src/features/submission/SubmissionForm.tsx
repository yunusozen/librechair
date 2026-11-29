import { useMemo, useState, type ReactNode } from "react";
import { Controller, useFieldArray, useForm, type Path } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { Link } from "@tanstack/react-router";
import { ArrowDown, ArrowUp, Plus, Trash2 } from "lucide-react";
import { ApiError } from "@/lib/api";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Field } from "@/components/ui/field";
import { buttonClass } from "@/components/ui/link-button";
import { SelectField } from "@/components/ui/select";
import { TextareaField } from "@/components/ui/textarea";
import { cn } from "@/lib/cn";
import type { SubAuthorInput, SubInput, SubSettings } from "./api";
import { DoubleBlindNotice, FileDropzone, KeywordInput } from "./components";

const ABSTRACT_MIN = 50;
const ABSTRACT_MAX = 5000;
const MAX_AUTHORS = 20;

const authorSchema = z.object({
  firstName: z.string().trim().min(1, "First name is required."),
  lastName: z.string().trim().min(1, "Last name is required."),
  email: z.string().trim().min(1, "Email is required.").email("Enter a valid email address."),
  affiliation: z.string().trim(),
  country: z.string().trim(),
  isCorresponding: z.boolean(),
  isPresenter: z.boolean(),
});

function makeSchema(hasTracks: boolean) {
  return z.object({
    title: z.string().trim().min(5, "The title must be at least 5 characters.").max(300, "The title must be at most 300 characters."),
    abstract: z
      .string()
      .trim()
      .min(ABSTRACT_MIN, `The abstract must be at least ${ABSTRACT_MIN} characters.`)
      .max(ABSTRACT_MAX, `The abstract must be at most ${ABSTRACT_MAX} characters.`),
    keywords: z.array(z.string()).min(1, "Add at least one keyword.").max(10, "Use at most 10 keywords."),
    trackId: hasTracks ? z.string().min(1, "Choose a track.") : z.string(),
    topicIds: z.array(z.string()),
    authors: z
      .array(authorSchema)
      .min(1, "Add at least one author.")
      .max(MAX_AUTHORS, `At most ${MAX_AUTHORS} authors.`)
      .superRefine((authors, ctx) => {
        if (!authors.some((a) => a.isCorresponding)) ctx.addIssue({ code: "custom", message: "Mark at least one corresponding author." });
        const seen = new Map<string, number>();
        authors.forEach((a, i) => {
          const key = a.email.trim().toLowerCase();
          if (!key) return;
          if (seen.has(key)) ctx.addIssue({ code: "custom", path: [i, "email"], message: "This email is already used by another author." });
          else seen.set(key, i);
        });
      }),
  });
}

type FormValues = z.infer<ReturnType<typeof makeSchema>>;

export const emptyAuthor = (): SubAuthorInput => ({
  firstName: "",
  lastName: "",
  email: "",
  affiliation: "",
  country: "",
  isCorresponding: false,
  isPresenter: false,
});

export type SubmitHandler = (input: SubInput, paper: File | null, onProgress: (fraction: number) => void) => Promise<void>;

/**
 * The paper form shared by "submit" and "edit". With `withFile`, a PDF is required and passed to `onSubmit`.
 * `onSubmit` should throw (ApiError) on failure; field errors are mapped onto the form.
 */
export function SubmissionForm({
  settings,
  initial,
  withFile,
  submitLabel,
  cancelTo,
  onSubmit,
}: {
  settings: Pick<SubSettings, "tracks" | "topics" | "blindReview" | "maxUploadMb">;
  initial: SubInput;
  withFile: boolean;
  submitLabel: string;
  cancelTo: string;
  onSubmit: SubmitHandler;
}) {
  const hasTracks = settings.tracks.length > 0;
  const schema = useMemo(() => makeSchema(hasTracks), [hasTracks]);
  const {
    register,
    control,
    handleSubmit,
    setError,
    watch,
    formState: { errors, isSubmitting },
  } = useForm<FormValues>({
    resolver: zodResolver(schema),
    defaultValues: {
      title: initial.title,
      abstract: initial.abstract,
      keywords: initial.keywords,
      trackId: initial.trackId ?? "",
      topicIds: initial.topicIds,
      authors: initial.authors.length ? initial.authors : [{ ...emptyAuthor(), isCorresponding: true }],
    },
  });
  const authors = useFieldArray({ control, name: "authors" });

  const [paper, setPaper] = useState<File | null>(null);
  const [paperError, setPaperError] = useState<string | null>(null);
  const [topError, setTopError] = useState<string | null>(null);
  const [progress, setProgress] = useState<number | null>(null);

  const abstract = watch("abstract") ?? "";
  const abstractChars = abstract.trim().length;
  const abstractWords = abstract.trim() ? abstract.trim().split(/\s+/).length : 0;

  const submit = async (v: FormValues) => {
    setTopError(null);
    if (withFile && !paper) {
      setPaperError("Attach the paper as a PDF.");
      return;
    }
    const input: SubInput = {
      title: v.title.trim(),
      abstract: v.abstract.trim(),
      keywords: v.keywords,
      trackId: v.trackId || null,
      topicIds: v.topicIds,
      authors: v.authors.map((a) => ({
        ...a,
        firstName: a.firstName.trim(),
        lastName: a.lastName.trim(),
        email: a.email.trim(),
        affiliation: a.affiliation.trim(),
        country: a.country.trim(),
      })),
    };
    try {
      setProgress(withFile ? 0 : null);
      await onSubmit(input, paper, (f) => setProgress(f));
    } catch (e) {
      setProgress(null);
      setTopError(mapServerError(e));
    }
  };

  /** Applies field errors; returns the message for the top alert (or null). */
  const mapServerError = (e: unknown): string | null => {
    if (!(e instanceof ApiError)) return "Network error. Please check your connection and try again.";
    if (e.code === "file_too_large" || e.status === 413) {
      const msg = e.fields.paper ?? `The PDF exceeds the upload limit of ${settings.maxUploadMb} MB.`;
      setPaperError(msg);
      return msg;
    }
    if (e.code === "submissions_closed" || e.status === 409) return e.message || "Submissions for this conference are closed.";
    const known = /^(title|abstract|keywords|trackId|topicIds|authors(\.\d+(\.\w+)?)?)$/;
    const leftovers: string[] = [];
    for (const [field, message] of Object.entries(e.fields)) {
      if (field === "paper") setPaperError(message);
      else if (field === "authors") setError("authors.root" as Path<FormValues>, { message });
      else if (known.test(field)) setError(field as Path<FormValues>, { message });
      else leftovers.push(message);
    }
    if (Object.keys(e.fields).length === 0) return e.message;
    return leftovers.length ? leftovers.join(" ") : "Please correct the highlighted fields.";
  };

  const authorsError = errors.authors?.root?.message ?? errors.authors?.message;
  const busyLabel = progress !== null && progress < 1 ? `Uploading ${Math.round(progress * 100)}%` : withFile ? "Submitting…" : "Saving…";

  return (
    <form onSubmit={handleSubmit(submit)} noValidate className="space-y-8">
      {topError && <Alert kind="error">{topError}</Alert>}

      <FormSection title="Paper" description="Title, abstract and classification of your paper.">
        <Field label="Title" required error={errors.title?.message} {...register("title")} />
        <TextareaField
          label="Abstract"
          required
          rows={9}
          error={errors.abstract?.message}
          hint={
            <span className={cn(abstractChars > ABSTRACT_MAX && "text-danger")}>
              {abstractWords} {abstractWords === 1 ? "word" : "words"} · {abstractChars} / {ABSTRACT_MAX} characters
              {abstractChars < ABSTRACT_MIN && ` (at least ${ABSTRACT_MIN})`}
            </span>
          }
          {...register("abstract")}
        />
        {errors.abstract && (
          <p className="-mt-3 text-sm text-muted">
            {abstractWords} words · {abstractChars} / {ABSTRACT_MAX} characters
          </p>
        )}
        <Controller
          control={control}
          name="keywords"
          render={({ field, fieldState }) => (
            <KeywordInput
              label="Keywords"
              required
              value={field.value}
              onChange={field.onChange}
              error={fieldState.error?.message}
              hint={`Press Enter or comma after each keyword · ${field.value.length} of 10`}
            />
          )}
        />
        {hasTracks && (
          <SelectField label="Track" required error={errors.trackId?.message} {...register("trackId")}>
            <option value="">Choose a track…</option>
            {settings.tracks.map((t) => (
              <option key={t.id} value={t.id}>
                {t.name}
              </option>
            ))}
          </SelectField>
        )}
        {settings.topics.length > 0 && (
          <Controller
            control={control}
            name="topicIds"
            render={({ field, fieldState }) => (
              <fieldset className="space-y-2">
                <legend className="text-sm font-medium text-ink">Topics</legend>
                <p className="text-sm text-muted">Select all topics that apply. They help match your paper with reviewers.</p>
                <div className="grid gap-2 pt-1 sm:grid-cols-2">
                  {settings.topics.map((t) => (
                    <Checkbox
                      key={t.id}
                      label={t.name}
                      checked={field.value.includes(t.id)}
                      onChange={(e) => field.onChange(e.target.checked ? [...field.value, t.id] : field.value.filter((id) => id !== t.id))}
                    />
                  ))}
                </div>
                {fieldState.error && <p className="text-sm text-danger">{fieldState.error.message}</p>}
              </fieldset>
            )}
          />
        )}
      </FormSection>

      <FormSection
        title="Authors"
        description="List the authors in the order they appear on the paper. At least one author must be corresponding; corresponding authors receive emails about this submission."
      >
        {authorsError && <Alert kind="error">{authorsError}</Alert>}
        <ol className="space-y-4">
          {authors.fields.map((f, i) => {
            const ae = errors.authors?.[i];
            return (
              <li key={f.id} className="rounded-lg border border-line bg-paper/60 p-4">
                <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
                  <p className="flex items-center gap-2 text-sm font-semibold">
                    <span className="grid size-6 place-items-center rounded-full bg-brand-soft text-xs text-brand">{i + 1}</span>
                    Author {i + 1}
                  </p>
                  <div className="flex items-center gap-1">
                    <IconButton label={`Move author ${i + 1} up`} disabled={i === 0} onClick={() => authors.move(i, i - 1)}>
                      <ArrowUp className="size-4" />
                    </IconButton>
                    <IconButton label={`Move author ${i + 1} down`} disabled={i === authors.fields.length - 1} onClick={() => authors.move(i, i + 1)}>
                      <ArrowDown className="size-4" />
                    </IconButton>
                    <IconButton label={`Remove author ${i + 1}`} disabled={authors.fields.length === 1} onClick={() => authors.remove(i)} danger>
                      <Trash2 className="size-4" />
                    </IconButton>
                  </div>
                </div>
                <div className="grid gap-3 sm:grid-cols-2">
                  <Field label="First name" required autoComplete="off" error={ae?.firstName?.message} {...register(`authors.${i}.firstName`)} />
                  <Field label="Last name" required autoComplete="off" error={ae?.lastName?.message} {...register(`authors.${i}.lastName`)} />
                  <Field label="Email" type="email" required autoComplete="off" error={ae?.email?.message} className="sm:col-span-2" {...register(`authors.${i}.email`)} />
                  <Field label="Affiliation" autoComplete="off" error={ae?.affiliation?.message} {...register(`authors.${i}.affiliation`)} />
                  <Field label="Country" autoComplete="off" error={ae?.country?.message} {...register(`authors.${i}.country`)} />
                </div>
                <div className="mt-3 flex flex-wrap gap-x-6 gap-y-2">
                  <Checkbox label="Corresponding" {...register(`authors.${i}.isCorresponding`)} />
                  <Checkbox label="Will present" {...register(`authors.${i}.isPresenter`)} />
                </div>
              </li>
            );
          })}
        </ol>
        <Button type="button" variant="secondary" disabled={authors.fields.length >= MAX_AUTHORS} onClick={() => authors.append(emptyAuthor())}>
          <Plus className="size-4" aria-hidden /> Add author
        </Button>
      </FormSection>

      {withFile && (
        <FormSection title="Paper file" description={`Upload the full paper as a single PDF (up to ${settings.maxUploadMb} MB).`}>
          {settings.blindReview === "double" && <DoubleBlindNotice />}
          <FileDropzone
            label="Paper (PDF)"
            file={paper}
            maxMb={settings.maxUploadMb}
            error={paperError}
            disabled={isSubmitting}
            onChange={(f) => {
              setPaper(f);
              setPaperError(null);
            }}
            onReject={setPaperError}
          />
        </FormSection>
      )}

      <div className="flex flex-col-reverse gap-3 border-t border-line pt-6 sm:flex-row sm:items-center sm:justify-end">
        <Link to={cancelTo} className={buttonClass("secondary")}>
          Cancel
        </Link>
        <Button type="submit" loading={isSubmitting}>
          {isSubmitting ? busyLabel : submitLabel}
        </Button>
      </div>
      {isSubmitting && progress !== null && (
        <div className="h-1.5 overflow-hidden rounded-full bg-line" role="progressbar" aria-label="Upload progress" aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(progress * 100)}>
          <div className="h-full bg-brand transition-[width]" style={{ width: `${Math.round(progress * 100)}%` }} />
        </div>
      )}
    </form>
  );
}

function FormSection({ title, description, children }: { title: string; description?: string; children: ReactNode }) {
  return (
    <Card>
      <div className="border-b border-line px-4 py-4 sm:px-6">
        <h2 className="text-xl font-semibold">{title}</h2>
        {description && <p className="mt-1 text-sm text-muted">{description}</p>}
      </div>
      <div className="space-y-5 px-4 py-5 sm:px-6">{children}</div>
    </Card>
  );
}

function IconButton({ label, onClick, disabled, danger, children }: { label: string; onClick: () => void; disabled?: boolean; danger?: boolean; children: ReactNode }) {
  return (
    <button
      type="button"
      onClick={onClick}
      disabled={disabled}
      aria-label={label}
      title={label}
      className={cn(
        "grid size-9 place-items-center rounded-md text-muted hover:bg-surface disabled:cursor-not-allowed disabled:opacity-40",
        danger ? "hover:text-danger" : "hover:text-ink",
      )}
    >
      {children}
    </button>
  );
}

/** Author prefilled from the signed-in user's profile. */
export function authorFromMe(me: { firstName: string; lastName: string; email: string; affiliation: string; country: string } | null): SubAuthorInput {
  if (!me) return { ...emptyAuthor(), isCorresponding: true };
  return {
    firstName: me.firstName,
    lastName: me.lastName,
    email: me.email,
    affiliation: me.affiliation,
    country: me.country,
    isCorresponding: true,
    isPresenter: false,
  };
}

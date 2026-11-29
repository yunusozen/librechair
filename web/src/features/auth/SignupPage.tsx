import { useState } from "react";
import { Link } from "@tanstack/react-router";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { MailCheck } from "lucide-react";
import { call, client } from "@/lib/api";
import { applyServerErrors } from "@/lib/forms";
import { AuthShell } from "@/components/layout";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Field } from "@/components/ui/field";

const schema = z
  .object({
    firstName: z.string().trim().min(1, "Required"),
    lastName: z.string().trim().min(1, "Required"),
    title: z.string().optional(),
    email: z.email("Enter a valid email address"),
    affiliation: z.string().trim().min(1, "Required"),
    country: z.string().optional(),
    password: z.string().min(10, "Use at least 10 characters"),
    confirm: z.string(),
  })
  .refine((v) => v.password === v.confirm, { path: ["confirm"], message: "Passwords do not match" });
type Form = z.infer<typeof schema>;

export function SignupPage() {
  const [doneEmail, setDoneEmail] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const { register, handleSubmit, setError: setFieldError, formState } = useForm<Form>({ resolver: zodResolver(schema) });
  const errors = formState.errors;

  const onSubmit = async ({ confirm: _confirm, ...v }: Form) => {
    setError(null);
    try {
      await call(client.POST("/api/auth/signup", { body: v }));
      setDoneEmail(v.email);
    } catch (e) {
      setError(applyServerErrors(e, setFieldError));
    }
  };

  if (doneEmail) {
    return (
      <AuthShell title="Check your inbox">
        <div className="space-y-3 text-center">
          <MailCheck className="mx-auto size-10 text-success" />
          <p>
            We sent a verification link to <strong>{doneEmail}</strong>.
          </p>
          <p className="text-sm text-muted">Open it to activate your account, then sign in. The link is valid for 72 hours.</p>
          <Link to="/login" className="inline-block pt-2 text-sm font-medium text-brand hover:underline">
            Go to sign in
          </Link>
        </div>
      </AuthShell>
    );
  }

  return (
    <AuthShell
      title="Create your account"
      subtitle="One account to submit papers, review, and organise conferences."
      footer={
        <>
          Already have an account?{" "}
          <Link to="/login" className="font-medium text-brand hover:underline">
            Sign in
          </Link>
        </>
      }
    >
      <form onSubmit={handleSubmit(onSubmit)} className="space-y-4" noValidate>
        {error && <Alert kind="error">{error}</Alert>}
        <div className="grid grid-cols-2 gap-3">
          <Field label="First name" required autoComplete="given-name" error={errors.firstName?.message} {...register("firstName")} />
          <Field label="Last name" required autoComplete="family-name" error={errors.lastName?.message} {...register("lastName")} />
        </div>
        <Field label="Academic title" placeholder="e.g. Prof. Dr." error={errors.title?.message} {...register("title")} />
        <Field label="Email" type="email" required autoComplete="email" error={errors.email?.message} {...register("email")} />
        <Field label="Affiliation" required placeholder="University / institution" autoComplete="organization" error={errors.affiliation?.message} {...register("affiliation")} />
        <Field label="Country" autoComplete="country-name" error={errors.country?.message} {...register("country")} />
        <Field label="Password" type="password" required autoComplete="new-password" hint="At least 10 characters." error={errors.password?.message} {...register("password")} />
        <Field label="Confirm password" type="password" required autoComplete="new-password" error={errors.confirm?.message} {...register("confirm")} />
        <Button type="submit" className="w-full" loading={formState.isSubmitting}>
          Create account
        </Button>
      </form>
    </AuthShell>
  );
}

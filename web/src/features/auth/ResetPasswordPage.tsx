import { useState } from "react";
import { Link, useSearch } from "@tanstack/react-router";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { call, client } from "@/lib/api";
import { applyServerErrors } from "@/lib/forms";
import { AuthShell } from "@/components/layout";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Field } from "@/components/ui/field";

const schema = z
  .object({ password: z.string().min(10, "Use at least 10 characters"), confirm: z.string() })
  .refine((v) => v.password === v.confirm, { path: ["confirm"], message: "Passwords do not match" });
type Form = z.infer<typeof schema>;

export function ResetPasswordPage() {
  const { token } = useSearch({ from: "/reset-password" });
  const [done, setDone] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const { register, handleSubmit, setError: setFieldError, formState } = useForm<Form>({ resolver: zodResolver(schema) });

  const onSubmit = async (v: Form) => {
    setError(null);
    try {
      await call(client.POST("/api/auth/password/reset", { body: { token: token ?? "", password: v.password } }));
      setDone(true);
    } catch (e) {
      setError(applyServerErrors(e, setFieldError));
    }
  };

  return (
    <AuthShell title="Choose a new password">
      {done ? (
        <div className="space-y-4">
          <Alert kind="success">Your password was changed. For security, all sessions were signed out.</Alert>
          <Link to="/login" className="block text-center font-medium text-brand hover:underline">
            Sign in
          </Link>
        </div>
      ) : (
        <form onSubmit={handleSubmit(onSubmit)} className="space-y-4" noValidate>
          {error && (
            <Alert kind="error">
              {error}{" "}
              <Link to="/forgot-password" className="font-medium underline">
                Request a new link
              </Link>
            </Alert>
          )}
          <Field label="New password" type="password" required autoComplete="new-password" hint="At least 10 characters." error={formState.errors.password?.message} {...register("password")} />
          <Field label="Confirm new password" type="password" required autoComplete="new-password" error={formState.errors.confirm?.message} {...register("confirm")} />
          <Button type="submit" className="w-full" loading={formState.isSubmitting}>
            Change password
          </Button>
        </form>
      )}
    </AuthShell>
  );
}

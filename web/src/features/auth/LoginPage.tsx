import { useState } from "react";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { useForm } from "react-hook-form";
import { ApiError, call, client } from "@/lib/api";
import { useSetMe } from "@/lib/auth";
import { AuthShell } from "@/components/layout";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Field } from "@/components/ui/field";

type Form = { email: string; password: string };

export function LoginPage() {
  const { redirect } = useSearch({ from: "/login" });
  const navigate = useNavigate();
  const setMe = useSetMe();
  const [error, setError] = useState<ApiError | null>(null);
  const [resent, setResent] = useState(false);
  const { register, handleSubmit, getValues, formState } = useForm<Form>();

  const onSubmit = async (v: Form) => {
    setError(null);
    try {
      const me = await call(client.POST("/api/auth/login", { body: v }));
      setMe(me);
      navigate({ to: redirect ?? "/" });
    } catch (e) {
      setError(e instanceof ApiError ? e : new ApiError(0, "network", "Network error. Please try again."));
    }
  };

  const resend = async () => {
    await call(client.POST("/api/auth/resend-verification", { body: { email: getValues("email") } }));
    setResent(true);
  };

  return (
    <AuthShell
      title="Sign in"
      subtitle="Authors, reviewers and organisers use the same account."
      footer={
        <>
          New here?{" "}
          <Link to="/signup" className="font-medium text-brand hover:underline">
            Create an account
          </Link>
        </>
      }
    >
      <form onSubmit={handleSubmit(onSubmit)} className="space-y-4" noValidate>
        {error && (
          <Alert kind="error">
            {error.message}
            {error.code === "email_not_verified" &&
              (resent ? (
                <p className="mt-1">A new verification link is on its way.</p>
              ) : (
                <button type="button" onClick={resend} className="mt-1 block font-medium underline">
                  Send the link again
                </button>
              ))}
          </Alert>
        )}
        <Field label="Email" type="email" autoComplete="email" required {...register("email", { required: true })} />
        <Field label="Password" type="password" autoComplete="current-password" required {...register("password", { required: true })} />
        <div className="flex justify-end">
          <Link to="/forgot-password" className="text-sm text-brand hover:underline">
            Forgot password?
          </Link>
        </div>
        <Button type="submit" className="w-full" loading={formState.isSubmitting}>
          Sign in
        </Button>
      </form>
    </AuthShell>
  );
}

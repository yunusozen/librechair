import { useState } from "react";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { call, client, type Me } from "@/lib/api";
import { useMe, useSetMe } from "@/lib/auth";
import { applyServerErrors } from "@/lib/forms";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card, CardBody, CardHeader } from "@/components/ui/card";
import { Field } from "@/components/ui/field";

export function AccountPage() {
  const me = useMe();
  if (!me) return null;
  return (
    <div className="mx-auto max-w-2xl space-y-6">
      <div>
        <h1 className="text-3xl font-semibold">Account</h1>
        <p className="mt-1 text-sm text-muted">{me.email}</p>
      </div>
      <ProfileForm me={me} />
      <PasswordForm />
    </div>
  );
}

type ProfileValues = Pick<Me, "firstName" | "lastName" | "title" | "affiliation" | "country" | "orcid">;

function ProfileForm({ me }: { me: Me }) {
  const setMe = useSetMe();
  const [status, setStatus] = useState<{ kind: "success" | "error"; text: string } | null>(null);
  const { register, handleSubmit, setError, formState } = useForm<ProfileValues>({
    defaultValues: { firstName: me.firstName, lastName: me.lastName, title: me.title, affiliation: me.affiliation, country: me.country, orcid: me.orcid },
  });

  const onSubmit = async ({ firstName, lastName, title, affiliation, country, orcid }: ProfileValues) => {
    setStatus(null);
    try {
      const body = { firstName, lastName, title, affiliation, country, orcid };
      setMe(await call(client.PUT("/api/auth/profile", { body })));
      setStatus({ kind: "success", text: "Profile saved." });
    } catch (e) {
      const msg = applyServerErrors(e, setError);
      if (msg) setStatus({ kind: "error", text: msg });
    }
  };

  const e = formState.errors;
  return (
    <Card>
      <CardHeader title="Profile" description="Shown to conference organisers and used on letters and certificates." />
      <CardBody>
        <form onSubmit={handleSubmit(onSubmit)} className="space-y-4" noValidate>
          {status && <Alert kind={status.kind}>{status.text}</Alert>}
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="First name" required error={e.firstName?.message} {...register("firstName")} />
            <Field label="Last name" required error={e.lastName?.message} {...register("lastName")} />
            <Field label="Academic title" placeholder="e.g. Prof. Dr." {...register("title")} />
            <Field label="ORCID" placeholder="0000-0000-0000-0000" error={e.orcid?.message} {...register("orcid")} />
            <Field label="Affiliation" {...register("affiliation")} />
            <Field label="Country" {...register("country")} />
          </div>
          <div className="flex justify-end">
            <Button type="submit" loading={formState.isSubmitting}>
              Save profile
            </Button>
          </div>
        </form>
      </CardBody>
    </Card>
  );
}

const pwSchema = z
  .object({ currentPassword: z.string().min(1, "Required"), newPassword: z.string().min(10, "Use at least 10 characters"), confirm: z.string() })
  .refine((v) => v.newPassword === v.confirm, { path: ["confirm"], message: "Passwords do not match" });
type PwValues = z.infer<typeof pwSchema>;

function PasswordForm() {
  const [status, setStatus] = useState<{ kind: "success" | "error"; text: string } | null>(null);
  const { register, handleSubmit, setError, reset, formState } = useForm<PwValues>({ resolver: zodResolver(pwSchema) });

  const onSubmit = async ({ currentPassword, newPassword }: PwValues) => {
    setStatus(null);
    try {
      await call(client.POST("/api/auth/password/change", { body: { currentPassword, newPassword } }));
      reset();
      setStatus({ kind: "success", text: "Password changed. Other sessions were signed out." });
    } catch (e) {
      const msg = applyServerErrors(e, setError);
      if (msg) setStatus({ kind: "error", text: msg });
    }
  };

  const e = formState.errors;
  return (
    <Card>
      <CardHeader title="Password" />
      <CardBody>
        <form onSubmit={handleSubmit(onSubmit)} className="space-y-4" noValidate>
          {status && <Alert kind={status.kind}>{status.text}</Alert>}
          <Field label="Current password" type="password" autoComplete="current-password" error={e.currentPassword?.message} {...register("currentPassword")} />
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="New password" type="password" autoComplete="new-password" error={e.newPassword?.message} {...register("newPassword")} />
            <Field label="Confirm new password" type="password" autoComplete="new-password" error={e.confirm?.message} {...register("confirm")} />
          </div>
          <div className="flex justify-end">
            <Button type="submit" variant="secondary" loading={formState.isSubmitting}>
              Change password
            </Button>
          </div>
        </form>
      </CardBody>
    </Card>
  );
}

import { useEffect, useRef, useState } from "react";
import { Link, useSearch } from "@tanstack/react-router";
import { CheckCircle2, Loader2, XCircle } from "lucide-react";
import { ApiError, call, client } from "@/lib/api";
import { AuthShell } from "@/components/layout";

export function VerifyEmailPage() {
  const { token } = useSearch({ from: "/verify-email" });
  const [state, setState] = useState<"working" | "ok" | "error">("working");
  const [message, setMessage] = useState("");
  const started = useRef(false);

  useEffect(() => {
    if (started.current) return; // tokens are single-use; avoid StrictMode double call
    started.current = true;
    if (!token) {
      setState("error");
      setMessage("The verification link is incomplete.");
      return;
    }
    call(client.POST("/api/auth/verify-email", { body: { token } }))
      .then(() => setState("ok"))
      .catch((e) => {
        setState("error");
        setMessage(e instanceof ApiError ? e.message : "Network error.");
      });
  }, [token]);

  return (
    <AuthShell title="Email verification">
      <div className="space-y-3 text-center">
        {state === "working" && <Loader2 className="mx-auto size-8 animate-spin text-muted" />}
        {state === "ok" && (
          <>
            <CheckCircle2 className="mx-auto size-10 text-success" />
            <p>Your email address is verified.</p>
            <Link to="/login" className="inline-block font-medium text-brand hover:underline">
              Sign in
            </Link>
          </>
        )}
        {state === "error" && (
          <>
            <XCircle className="mx-auto size-10 text-danger" />
            <p>{message}</p>
            <p className="text-sm text-muted">Try signing in; you can request a new link from there.</p>
            <Link to="/login" className="inline-block font-medium text-brand hover:underline">
              Go to sign in
            </Link>
          </>
        )}
      </div>
    </AuthShell>
  );
}

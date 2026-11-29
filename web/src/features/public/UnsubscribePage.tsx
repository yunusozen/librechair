import { useState } from "react";
import { useParams } from "@tanstack/react-router";
import { CheckCircle2, XCircle } from "lucide-react";
import { ApiError, call, client } from "@/lib/api";
import { AuthShell } from "@/components/layout";
import { Button } from "@/components/ui/button";

/** /unsubscribe/$token — the link at the bottom of conference announcements. Asks for a click so
 * that mail scanners opening links do not unsubscribe people. */
export function UnsubscribePage() {
  const { token } = useParams({ from: "/unsubscribe/$token" });
  const [state, setState] = useState<"ask" | "working" | "ok" | "error">("ask");
  const [message, setMessage] = useState("");

  const confirm = () => {
    setState("working");
    call(client.POST("/api/unsubscribe/{token}", { params: { path: { token } } }))
      .then(() => setState("ok"))
      .catch((e) => {
        setState("error");
        setMessage(e instanceof ApiError ? e.message : "Network error.");
      });
  };

  return (
    <AuthShell title="Unsubscribe">
      <div className="space-y-4 text-center">
        {(state === "ask" || state === "working") && (
          <>
            <p>Stop receiving conference announcements (such as calls for papers) sent through this site?</p>
            <p className="text-sm text-muted">Emails about your own account, submissions and reviews are not affected.</p>
            <Button type="button" onClick={confirm} loading={state === "working"}>
              Unsubscribe
            </Button>
          </>
        )}
        {state === "ok" && (
          <>
            <CheckCircle2 className="mx-auto size-10 text-success" />
            <p>You are unsubscribed. You will not receive further announcements from this site.</p>
          </>
        )}
        {state === "error" && (
          <>
            <XCircle className="mx-auto size-10 text-danger" />
            <p>{message || "This unsubscribe link is not valid."}</p>
          </>
        )}
      </div>
    </AuthShell>
  );
}

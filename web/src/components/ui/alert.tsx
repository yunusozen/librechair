import type { ReactNode } from "react";
import { AlertCircle, CheckCircle2, Info } from "lucide-react";
import { cn } from "@/lib/cn";

const styles = {
  error: { box: "bg-danger-soft text-danger border-danger/20", Icon: AlertCircle },
  success: { box: "bg-success-soft text-success border-success/20", Icon: CheckCircle2 },
  info: { box: "bg-brand-soft text-brand border-brand/15", Icon: Info },
};

export function Alert({ kind = "info", children, className }: { kind?: keyof typeof styles; children: ReactNode; className?: string }) {
  const { box, Icon } = styles[kind];
  return (
    <div role={kind === "error" ? "alert" : "status"} className={cn("flex gap-2.5 rounded-md border px-3.5 py-3 text-sm", box, className)}>
      <Icon className="mt-0.5 size-4 shrink-0" aria-hidden />
      <div className="min-w-0">{children}</div>
    </div>
  );
}

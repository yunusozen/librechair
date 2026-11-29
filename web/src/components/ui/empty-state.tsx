import type { ReactNode } from "react";
import { cn } from "@/lib/cn";

export function EmptyState({ icon, title, children, action, className }: { icon?: ReactNode; title: string; children?: ReactNode; action?: ReactNode; className?: string }) {
  return (
    <div className={cn("rounded-xl border border-dashed border-line px-6 py-10 text-center", className)}>
      {icon && <div className="mx-auto mb-3 grid size-10 place-items-center rounded-full bg-brand-soft text-brand [&>svg]:size-5">{icon}</div>}
      <h3 className="text-lg font-semibold">{title}</h3>
      {children && <div className="mx-auto mt-1 max-w-md text-sm text-muted">{children}</div>}
      {action && <div className="mt-4 flex justify-center">{action}</div>}
    </div>
  );
}

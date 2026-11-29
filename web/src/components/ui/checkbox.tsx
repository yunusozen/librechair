import { forwardRef, useId, type InputHTMLAttributes, type ReactNode } from "react";
import { cn } from "@/lib/cn";

interface CheckboxProps extends Omit<InputHTMLAttributes<HTMLInputElement>, "type"> {
  label: ReactNode;
  description?: ReactNode;
  /** Render as a toggle switch instead of a box. */
  toggle?: boolean;
}

/** Checkbox (or switch) with a label and optional description underneath. */
export const Checkbox = forwardRef<HTMLInputElement, CheckboxProps>(({ label, description, toggle, className, id, ...props }, ref) => {
  const autoId = useId();
  const inputId = id ?? autoId;
  return (
    <div className={cn("flex items-start gap-3", props.disabled && "opacity-60", className)}>
      <span className="relative mt-0.5 inline-flex shrink-0">
        <input
          ref={ref}
          id={inputId}
          type="checkbox"
          role={toggle ? "switch" : undefined}
          aria-describedby={description ? `${inputId}-desc` : undefined}
          className={cn(
            "peer cursor-pointer appearance-none border border-line bg-surface transition-colors",
            "checked:border-brand checked:bg-brand focus-visible:outline-2 focus-visible:outline-brand disabled:cursor-not-allowed",
            toggle ? "h-5 w-9 rounded-full" : "size-4 rounded",
          )}
          {...props}
        />
        {toggle ? (
          <span
            aria-hidden
            className="pointer-events-none absolute left-0.5 top-0.5 size-4 rounded-full bg-white shadow-sm ring-1 ring-line transition-transform peer-checked:translate-x-4 peer-checked:ring-0"
          />
        ) : (
          <svg aria-hidden viewBox="0 0 16 16" className="pointer-events-none absolute inset-0 hidden size-4 text-white peer-checked:block">
            <path d="M4 8.5l2.5 2.5L12 5.5" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" />
          </svg>
        )}
      </span>
      <span className="min-w-0 text-sm">
        <label htmlFor={inputId} className="cursor-pointer font-medium text-ink">
          {label}
        </label>
        {description && (
          <span id={`${inputId}-desc`} className="mt-0.5 block text-muted">
            {description}
          </span>
        )}
      </span>
    </div>
  );
});
Checkbox.displayName = "Checkbox";

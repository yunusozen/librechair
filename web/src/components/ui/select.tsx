import { forwardRef, useId, type ReactNode, type SelectHTMLAttributes } from "react";
import { ChevronDown } from "lucide-react";
import { cn } from "@/lib/cn";

const selectClass =
  "block h-10 w-full appearance-none rounded-md border bg-surface pl-3 pr-9 text-sm text-ink focus:border-brand focus:outline-none focus:ring-2 focus:ring-brand/20 disabled:opacity-60";

/** Bare styled <select> (bring your own label). */
export const Select = forwardRef<HTMLSelectElement, SelectHTMLAttributes<HTMLSelectElement> & { invalid?: boolean }>(
  ({ className, invalid, children, ...props }, ref) => (
    <div className={cn("relative", className)}>
      <select ref={ref} aria-invalid={invalid || undefined} className={cn(selectClass, invalid ? "border-danger" : "border-line")} {...props}>
        {children}
      </select>
      <ChevronDown className="pointer-events-none absolute right-3 top-1/2 size-4 -translate-y-1/2 text-muted" aria-hidden />
    </div>
  ),
);
Select.displayName = "Select";

interface SelectFieldProps extends SelectHTMLAttributes<HTMLSelectElement> {
  label: string;
  error?: string;
  hint?: ReactNode;
}

/** Labelled select with inline error and hint (same look as Field). */
export const SelectField = forwardRef<HTMLSelectElement, SelectFieldProps>(({ label, error, hint, className, id, children, ...props }, ref) => {
  const autoId = useId();
  const inputId = id ?? autoId;
  return (
    <div className={cn("space-y-1.5", className)}>
      <label htmlFor={inputId} className="block text-sm font-medium text-ink">
        {label}
        {props.required && <span className="ml-0.5 text-danger">*</span>}
      </label>
      <Select ref={ref} id={inputId} invalid={!!error} aria-describedby={error ? `${inputId}-error` : undefined} {...props}>
        {children}
      </Select>
      {error ? (
        <p id={`${inputId}-error`} className="text-sm text-danger">
          {error}
        </p>
      ) : (
        hint && <p className="text-sm text-muted">{hint}</p>
      )}
    </div>
  );
});
SelectField.displayName = "SelectField";

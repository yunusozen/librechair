import { cn } from "@/lib/cn";

type Variant = "primary" | "secondary" | "ghost";

const variants: Record<Variant, string> = {
  primary: "bg-brand text-white hover:bg-brand-hover shadow-sm",
  secondary: "bg-surface text-ink border border-line hover:bg-paper",
  ghost: "text-ink hover:bg-brand-soft",
};

/** Button look for links: `<Link className={buttonClass("secondary")}>`. */
export function buttonClass(variant: Variant = "primary", className?: string) {
  return cn("inline-flex h-10 items-center justify-center gap-2 rounded-md px-4 text-sm font-medium transition-colors", variants[variant], className);
}

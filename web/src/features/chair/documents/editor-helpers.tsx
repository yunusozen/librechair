import { useEffect, useState } from "react";
import { Check, Copy } from "lucide-react";
import { cn } from "@/lib/cn";

/** Value that follows `value` after it has been stable for `ms`. */
export function useDebounced<T>(value: T, ms = 400): T {
  const [v, setV] = useState(value);
  useEffect(() => {
    const t = window.setTimeout(() => setV(value), ms);
    return () => window.clearTimeout(t);
  }, [value, ms]);
  return v;
}

/**
 * Inserts `text` at the caret of `el` (replacing the selection) and reports the new value through `set`.
 * Falls back to appending when there is no element. Restores focus and caret after React re-renders.
 */
export function insertAtCursor(el: HTMLInputElement | HTMLTextAreaElement | null, current: string, text: string, set: (v: string) => void) {
  if (!el) {
    set(current + text);
    return;
  }
  const start = el.selectionStart ?? current.length;
  const end = el.selectionEnd ?? current.length;
  set(current.slice(0, start) + text + current.slice(end));
  const caret = start + text.length;
  requestAnimationFrame(() => {
    el.focus();
    el.setSelectionRange(caret, caret);
  });
}

export async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    return false;
  }
}

/** Clickable placeholder reference: click the token to insert it, the icon to copy it. */
export function PlaceholderList({
  items,
  onInsert,
  target,
  className,
}: {
  items: { token: string; description: string }[];
  onInsert: (token: string) => void;
  /** Name of the field the token will be inserted into (shown in the hint). */
  target?: string;
  className?: string;
}) {
  const [copied, setCopied] = useState<string | null>(null);
  useEffect(() => {
    if (!copied) return;
    const t = window.setTimeout(() => setCopied(null), 1500);
    return () => window.clearTimeout(t);
  }, [copied]);
  if (items.length === 0) return null;
  return (
    <div className={cn("rounded-lg border border-line bg-paper/60 p-3", className)}>
      <p className="text-sm font-medium">Placeholders</p>
      <p className="mt-0.5 text-xs text-muted">Click a placeholder to insert it at the cursor{target ? ` (${target})` : ""}.</p>
      <ul className="mt-2 space-y-1.5">
        {items.map((p) => (
          <li key={p.token} className="flex items-start gap-1.5">
            <button
              type="button"
              // Keep focus (and the caret) in the editor while clicking.
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => onInsert(p.token)}
              className="shrink-0 rounded border border-line bg-surface px-1.5 py-0.5 font-mono text-xs text-brand hover:border-brand hover:bg-brand-soft"
              title={`Insert ${p.token}`}
            >
              {p.token}
            </button>
            <button
              type="button"
              onMouseDown={(e) => e.preventDefault()}
              onClick={async () => {
                if (await copyText(p.token)) setCopied(p.token);
              }}
              className="mt-0.5 shrink-0 rounded p-0.5 text-muted hover:bg-ink/10 hover:text-ink"
              aria-label={`Copy ${p.token}`}
              title="Copy"
            >
              {copied === p.token ? <Check className="size-3.5 text-success" aria-hidden /> : <Copy className="size-3.5" aria-hidden />}
            </button>
            <span className="min-w-0 text-xs text-muted">{p.description}</span>
          </li>
        ))}
      </ul>
    </div>
  );
}

export const monoTextarea = "[&_textarea]:font-mono [&_textarea]:text-[13px] [&_textarea]:leading-5";

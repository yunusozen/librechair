import { useEffect, useId, useRef, useState, type DragEvent, type KeyboardEvent } from "react";
import { AlertTriangle, FileText, UploadCloud, X } from "lucide-react";
import { Badge, type BadgeTone } from "@/components/ui/badge";
import { cn } from "@/lib/cn";
import { clearFlash, peekFlash } from "./nav";
import type { SubFileKind, SubStatus } from "./api";

export const SUB_STATUS_LABELS: Record<SubStatus, string> = {
  submitted: "Submitted",
  accepted: "Accepted",
  rejected: "Rejected",
  withdrawn: "Withdrawn",
};

const subStatusTones: Record<SubStatus, BadgeTone> = {
  submitted: "brand",
  accepted: "success",
  rejected: "danger",
  withdrawn: "neutral",
};

export function SubStatusBadge({ status }: { status: SubStatus }) {
  return <Badge tone={subStatusTones[status]}>{SUB_STATUS_LABELS[status]}</Badge>;
}

export const FILE_KIND_LABELS: Record<SubFileKind, string> = {
  paper: "Paper",
  supplementary: "Supplementary material",
  camera_ready: "Camera-ready",
};

/** "1.4 MB", "820 KB", "12 bytes". */
export function formatBytes(n: number): string {
  if (n < 1024) return `${n} bytes`;
  if (n < 1024 * 1024) return `${Math.round(n / 1024)} KB`;
  return `${(n / (1024 * 1024)).toFixed(n < 10 * 1024 * 1024 ? 1 : 0)} MB`;
}

/** Reads (and clears after mount) a one-shot banner set with setFlash(key). */
export function useFlash(key: string): [string | null, () => void] {
  const [msg, setMsg] = useState(() => peekFlash(key));
  useEffect(() => clearFlash(key), [key]);
  return [msg, () => setMsg(null)];
}

/** Reminder shown when the conference uses double-blind review. */
export function DoubleBlindNotice() {
  return (
    <div role="note" className="flex gap-3 rounded-md border border-accent/40 bg-accent/10 px-4 py-3 text-sm text-ink">
      <AlertTriangle className="mt-0.5 size-5 shrink-0 text-accent" aria-hidden />
      <div>
        <p className="font-semibold">This conference uses double-blind review.</p>
        <p className="mt-0.5 text-muted">
          Remove author names, affiliations, acknowledgements and self-identifying references from the PDF (including its document properties) before
          uploading.
        </p>
      </div>
    </div>
  );
}

/**
 * Drag-and-drop file picker for a single file. Checks size (and, if `pdfOnly`, type) client-side;
 * invalid picks are reported through `error` via `onReject` and do not change `file`.
 */
export function FileDropzone({
  label,
  file,
  onChange,
  maxMb,
  pdfOnly = true,
  error,
  onReject,
  disabled,
}: {
  label: string;
  file: File | null;
  onChange: (f: File | null) => void;
  maxMb: number;
  pdfOnly?: boolean;
  error?: string | null;
  onReject?: (message: string) => void;
  disabled?: boolean;
}) {
  const inputRef = useRef<HTMLInputElement>(null);
  const id = useId();
  const [over, setOver] = useState(false);

  const pick = (f: File | undefined | null) => {
    if (!f) return;
    if (pdfOnly && f.type !== "application/pdf" && !f.name.toLowerCase().endsWith(".pdf")) {
      onReject?.("Please choose a PDF file.");
      return;
    }
    if (!pdfOnly && !/\.(pdf|zip)$/i.test(f.name)) {
      onReject?.("Please choose a PDF or ZIP file.");
      return;
    }
    if (f.size > maxMb * 1024 * 1024) {
      onReject?.(`The file is ${formatBytes(f.size)}; the limit is ${maxMb} MB.`);
      return;
    }
    if (f.size === 0) {
      onReject?.("The file is empty.");
      return;
    }
    onChange(f);
  };

  const onDrop = (e: DragEvent) => {
    e.preventDefault();
    setOver(false);
    if (!disabled) pick(e.dataTransfer.files?.[0]);
  };

  return (
    <div className="space-y-1.5">
      <span id={`${id}-label`} className="block text-sm font-medium text-ink">
        {label}
      </span>
      {file ? (
        <div className={cn("flex items-center gap-3 rounded-md border bg-surface px-3 py-3", error ? "border-danger" : "border-line")}>
          <FileText className="size-6 shrink-0 text-brand" aria-hidden />
          <div className="min-w-0 flex-1">
            <p className="truncate text-sm font-medium">{file.name}</p>
            <p className="text-xs text-muted">{formatBytes(file.size)}</p>
          </div>
          <button
            type="button"
            disabled={disabled}
            onClick={() => {
              onChange(null);
              if (inputRef.current) inputRef.current.value = "";
            }}
            className="rounded-md p-1.5 text-muted hover:bg-paper hover:text-ink disabled:opacity-50"
            aria-label={`Remove ${file.name}`}
          >
            <X className="size-4" />
          </button>
        </div>
      ) : (
        <div
          onDragOver={(e) => {
            e.preventDefault();
            if (!disabled) setOver(true);
          }}
          onDragLeave={() => setOver(false)}
          onDrop={onDrop}
          className={cn(
            "rounded-md border-2 border-dashed px-4 py-8 text-center transition-colors",
            over ? "border-brand bg-brand-soft" : error ? "border-danger/60 bg-surface" : "border-line bg-surface",
          )}
        >
          <UploadCloud className="mx-auto size-8 text-muted" aria-hidden />
          <p className="mt-2 text-sm">
            <span className="hidden sm:inline">Drag and drop {pdfOnly ? "a PDF" : "a PDF or ZIP"} here, or </span>
            <button
              type="button"
              disabled={disabled}
              onClick={() => inputRef.current?.click()}
              aria-describedby={`${id}-label`}
              className="font-medium text-brand underline-offset-2 hover:underline"
            >
              {pdfOnly ? "choose a PDF" : "choose a PDF or ZIP"}
            </button>
          </p>
          <p className="mt-1 text-xs text-muted">
            {pdfOnly ? "PDF only, " : "PDF or ZIP, "}up to {maxMb} MB
          </p>
        </div>
      )}
      <input
        ref={inputRef}
        type="file"
        className="sr-only"
        tabIndex={-1}
        aria-hidden
        accept={pdfOnly ? "application/pdf,.pdf" : ".pdf,.zip,application/pdf,application/zip"}
        onChange={(e) => {
          pick(e.target.files?.[0]);
          e.target.value = "";
        }}
      />
      {error && (
        <p className="text-sm text-danger" role="alert">
          {error}
        </p>
      )}
    </div>
  );
}

/** Chip input: type and press Enter or comma to add; Backspace on empty input removes the last chip. */
export function KeywordInput({
  label,
  value,
  onChange,
  max = 10,
  error,
  hint,
  required,
}: {
  label: string;
  value: string[];
  onChange: (v: string[]) => void;
  max?: number;
  error?: string;
  hint?: string;
  required?: boolean;
}) {
  const id = useId();
  const [draft, setDraft] = useState("");

  const add = (raw: string) => {
    const parts = raw
      .split(",")
      .map((s) => s.trim().replace(/\s+/g, " "))
      .filter(Boolean);
    if (!parts.length) return;
    const next = [...value];
    for (const p of parts) {
      if (next.length >= max) break;
      if (!next.some((k) => k.toLowerCase() === p.toLowerCase())) next.push(p);
    }
    onChange(next);
    setDraft("");
  };

  const onKey = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Enter" || e.key === ",") {
      e.preventDefault();
      add(draft);
    } else if (e.key === "Backspace" && !draft && value.length) {
      onChange(value.slice(0, -1));
    }
  };

  const full = value.length >= max;
  return (
    <div className="space-y-1.5">
      <label htmlFor={id} className="block text-sm font-medium text-ink">
        {label}
        {required && <span className="ml-0.5 text-danger">*</span>}
      </label>
      <div
        className={cn(
          "flex min-h-10 flex-wrap items-center gap-1.5 rounded-md border bg-surface px-2 py-1.5 focus-within:border-brand focus-within:ring-2 focus-within:ring-brand/20",
          error ? "border-danger" : "border-line",
        )}
      >
        {value.map((k, i) => (
          <span key={k + i} className="inline-flex max-w-full items-center gap-1 rounded-full border border-brand/15 bg-brand-soft py-0.5 pl-2.5 pr-1 text-sm text-brand">
            <span className="truncate">{k}</span>
            <button
              type="button"
              onClick={() => onChange(value.filter((_, j) => j !== i))}
              className="rounded-full p-0.5 hover:bg-brand/10"
              aria-label={`Remove keyword ${k}`}
            >
              <X className="size-3" />
            </button>
          </span>
        ))}
        <input
          id={id}
          value={draft}
          disabled={full}
          onChange={(e) => {
            const v = e.target.value;
            if (v.includes(",")) add(v);
            else setDraft(v);
          }}
          onKeyDown={onKey}
          onBlur={() => add(draft)}
          aria-invalid={!!error}
          aria-describedby={`${id}-help`}
          placeholder={full ? "" : value.length ? "Add another…" : "Type a keyword and press Enter"}
          className="h-7 min-w-[8rem] flex-1 bg-transparent px-1 text-sm outline-none placeholder:text-muted/70 disabled:cursor-not-allowed"
        />
      </div>
      <p id={`${id}-help`} className={cn("text-sm", error ? "text-danger" : "text-muted")}>
        {error ?? hint ?? `${value.length} of ${max}`}
      </p>
    </div>
  );
}

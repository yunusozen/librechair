import type { FieldValues, Path, UseFormSetError } from "react-hook-form";
import { ApiError } from "./api";

/** Copies server-side field errors onto the form; returns a general message for anything else. */
export function applyServerErrors<T extends FieldValues>(err: unknown, setError: UseFormSetError<T>): string | null {
  if (err instanceof ApiError) {
    const entries = Object.entries(err.fields);
    for (const [field, message] of entries) setError(field as Path<T>, { message });
    return entries.length ? null : err.message;
  }
  return "Network error. Please check your connection and try again.";
}

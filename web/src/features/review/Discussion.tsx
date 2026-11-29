import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { MessagesSquare } from "lucide-react";
import { ApiError } from "@/lib/api";
import { formatInstant } from "@/lib/dates";
import { cn } from "@/lib/cn";
import { Button } from "@/components/ui/button";
import { TextareaField } from "@/components/ui/textarea";
import { PlainText, QueryError } from "@/features/conference/components";
import { discussionQuery, postComment, revKeys, type RevComment } from "./api";

/** PC discussion thread of one paper with a box to post. */
export function Discussion({ slug, submissionId, timeZone }: { slug: string; submissionId: string; timeZone: string }) {
  const qc = useQueryClient();
  const q = useQuery(discussionQuery(slug, submissionId));
  const [body, setBody] = useState("");
  const [error, setError] = useState<string | null>(null);
  const post = useMutation({
    mutationFn: () => postComment(slug, submissionId, body.trim()),
    onSuccess: (c) => {
      qc.setQueryData<RevComment[]>(revKeys.discussion(slug, submissionId), (old) => [...(old ?? []), c]);
      qc.invalidateQueries({ queryKey: revKeys.discussion(slug, submissionId) });
      setBody("");
    },
    onError: (e) => setError(e instanceof ApiError ? (e.fields.body ?? e.message) : "Network error. Please try again."),
  });

  return (
    <div className="space-y-4">
      {q.isPending ? (
        <p className="text-sm text-muted">Loading discussion…</p>
      ) : q.isError ? (
        <QueryError error={q.error} />
      ) : q.data.length === 0 ? (
        <p className="flex items-center gap-2 text-sm text-muted">
          <MessagesSquare className="size-4" aria-hidden /> No comments yet. Start the discussion with the other reviewers and the chairs.
        </p>
      ) : (
        <ol className="space-y-3">
          {q.data.map((c) => (
            <li key={c.id} className={cn("rounded-lg border px-4 py-3", c.isMine ? "border-brand/20 bg-brand-soft/50" : "border-line bg-surface")}>
              <p className="flex flex-wrap items-baseline gap-x-2 text-sm">
                <span className="font-semibold">{c.isMine ? "You" : c.authorLabel}</span>
                <time dateTime={c.createdAt} className="text-xs text-muted">
                  {formatInstant(c.createdAt, timeZone)}
                </time>
              </p>
              <PlainText text={c.body} className="mt-1 text-sm leading-relaxed" />
            </li>
          ))}
        </ol>
      )}
      <form
        className="space-y-2"
        onSubmit={(e) => {
          e.preventDefault();
          if (!body.trim()) {
            setError("Write a comment first.");
            return;
          }
          setError(null);
          post.mutate();
        }}
      >
        <TextareaField
          label="Add a comment"
          rows={3}
          value={body}
          error={error ?? undefined}
          hint="Visible to the chairs and the other reviewers of this paper, never to the authors."
          onChange={(e) => {
            setBody(e.target.value);
            setError(null);
          }}
        />
        <div className="flex justify-end">
          <Button type="submit" loading={post.isPending}>
            Post comment
          </Button>
        </div>
      </form>
    </div>
  );
}

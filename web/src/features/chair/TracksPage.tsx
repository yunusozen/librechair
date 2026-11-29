import { useState } from "react";
import { useForm } from "react-hook-form";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { ListTree, Pencil, Plus, Tag, Trash2, X } from "lucide-react";
import { ApiError, call, client, type Schemas } from "@/lib/api";
import { applyServerErrors } from "@/lib/forms";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card, CardBody } from "@/components/ui/card";
import { ConfirmDialog } from "@/components/ui/dialog";
import { EmptyState } from "@/components/ui/empty-state";
import { Field } from "@/components/ui/field";
import { TextareaField } from "@/components/ui/textarea";
import { SectionHeading } from "@/components/ui/page-header";
import { keys } from "@/features/conference/queries";
import { useManaged, useManagedSlug } from "./ManageLayout";

type Track = Schemas["ConfTrack"];
type TrackForm = { name: string; description: string; position: number };

function useInvalidate() {
  const qc = useQueryClient();
  const slug = useManagedSlug();
  return () => qc.invalidateQueries({ queryKey: keys.conference(slug) });
}

export function TracksPage() {
  return (
    <div className="space-y-6">
      <TracksSection />
      <TopicsSection />
    </div>
  );
}

function TracksSection() {
  const s = useManaged();
  const tracks = [...s.tracks].sort((a, b) => a.position - b.position);
  const [adding, setAdding] = useState(false);
  const [editing, setEditing] = useState<string | null>(null);
  const [deleting, setDeleting] = useState<Track | null>(null);
  const slug = useManagedSlug();
  const invalidate = useInvalidate();
  const del = useMutation({
    mutationFn: (id: string) => call(client.DELETE("/api/conferences/{slug}/tracks/{trackId}", { params: { path: { slug, trackId: id } } })),
    onSuccess: async () => {
      await invalidate();
      setDeleting(null);
    },
  });
  const nextPosition = tracks.length ? Math.max(...tracks.map((t) => t.position)) + 1 : 1;

  return (
    <Card>
      <CardBody>
        <div className="flex flex-wrap items-start justify-between gap-3">
          <SectionHeading title="Tracks" description="Authors choose a track when submitting. Lower positions are listed first." />
          {!adding && (
            <Button variant="secondary" onClick={() => setAdding(true)}>
              <Plus className="size-4" aria-hidden /> Add track
            </Button>
          )}
        </div>
        {adding && (
          <div className="mb-4 rounded-lg border border-line bg-paper p-4">
            <TrackEditor initial={{ name: "", description: "", position: nextPosition }} onDone={() => setAdding(false)} />
          </div>
        )}
        {tracks.length === 0 && !adding ? (
          <EmptyState icon={<ListTree />} title="No tracks yet">
            Tracks are optional. Add them if your conference has thematic tracks or special sessions.
          </EmptyState>
        ) : (
          <ul className="divide-y divide-line">
            {tracks.map((t) => (
              <li key={t.id} className="py-3">
                {editing === t.id ? (
                  <div className="rounded-lg border border-line bg-paper p-4">
                    <TrackEditor track={t} initial={{ name: t.name, description: t.description, position: t.position }} onDone={() => setEditing(null)} />
                  </div>
                ) : (
                  <div className="flex items-start gap-3">
                    <span className="mt-0.5 grid size-7 shrink-0 place-items-center rounded-md bg-brand-soft text-xs font-semibold text-brand" title="Position">
                      {t.position}
                    </span>
                    <div className="min-w-0 flex-1">
                      <p className="font-medium">{t.name}</p>
                      {t.description && <p className="mt-0.5 whitespace-pre-line text-sm text-muted">{t.description}</p>}
                    </div>
                    <div className="flex shrink-0 gap-1">
                      <Button variant="ghost" className="h-8 px-2" onClick={() => setEditing(t.id)} aria-label={`Edit ${t.name}`}>
                        <Pencil className="size-4" aria-hidden />
                      </Button>
                      <Button variant="ghost" className="h-8 px-2 text-danger" onClick={() => setDeleting(t)} aria-label={`Delete ${t.name}`}>
                        <Trash2 className="size-4" aria-hidden />
                      </Button>
                    </div>
                  </div>
                )}
              </li>
            ))}
          </ul>
        )}
      </CardBody>
      <ConfirmDialog
        open={!!deleting}
        onClose={() => {
          setDeleting(null);
          del.reset();
        }}
        onConfirm={() => deleting && del.mutate(deleting.id)}
        title="Delete track?"
        confirmLabel="Delete track"
        danger
        loading={del.isPending}
      >
        {del.error && <Alert kind="error">{del.error.message}</Alert>}
        <p>
          Delete <strong>{deleting?.name}</strong>? Existing submissions in this track are kept, but without a track.
        </p>
      </ConfirmDialog>
    </Card>
  );
}

function TrackEditor({ track, initial, onDone }: { track?: Track; initial: TrackForm; onDone: () => void }) {
  const slug = useManagedSlug();
  const invalidate = useInvalidate();
  const [error, setError] = useState<string | null>(null);
  const { register, handleSubmit, setError: setFieldError, formState } = useForm<TrackForm>({ defaultValues: initial });
  const e = formState.errors;
  const onSubmit = async (v: TrackForm) => {
    setError(null);
    const body = { name: v.name.trim(), description: v.description.trim(), position: v.position };
    try {
      if (track) await call(client.PUT("/api/conferences/{slug}/tracks/{trackId}", { params: { path: { slug, trackId: track.id } }, body }));
      else await call(client.POST("/api/conferences/{slug}/tracks", { params: { path: { slug } }, body }));
      await invalidate();
      onDone();
    } catch (err) {
      setError(applyServerErrors(err, setFieldError));
    }
  };
  return (
    <form onSubmit={handleSubmit(onSubmit)} noValidate className="space-y-3">
      {error && <Alert kind="error">{error}</Alert>}
      <div className="grid gap-3 sm:grid-cols-[1fr_7rem]">
        <Field label="Track name" required autoFocus error={e.name?.message} {...register("name", { validate: (v) => !!v.trim() || "Required" })} />
        <Field
          label="Position"
          type="number"
          error={e.position?.message}
          {...register("position", { valueAsNumber: true, validate: (n) => Number.isInteger(n) || "Whole number" })}
        />
      </div>
      <TextareaField label="Description" rows={2} error={e.description?.message} {...register("description")} />
      <div className="flex justify-end gap-2">
        <Button type="button" variant="ghost" onClick={onDone}>
          Cancel
        </Button>
        <Button type="submit" loading={formState.isSubmitting}>
          {track ? "Save track" : "Add track"}
        </Button>
      </div>
    </form>
  );
}

function TopicsSection() {
  const s = useManaged();
  const slug = useManagedSlug();
  const invalidate = useInvalidate();
  const [name, setName] = useState("");
  const [deleting, setDeleting] = useState<Schemas["ConfTopic"] | null>(null);
  const add = useMutation({
    mutationFn: (n: string) => call(client.POST("/api/conferences/{slug}/topics", { params: { path: { slug } }, body: { name: n } })),
    onSuccess: async () => {
      setName("");
      await invalidate();
    },
  });
  const del = useMutation({
    mutationFn: (id: string) => call(client.DELETE("/api/conferences/{slug}/topics/{topicId}", { params: { path: { slug, topicId: id } } })),
    onSuccess: async () => {
      await invalidate();
      setDeleting(null);
    },
  });
  const addError = add.error instanceof ApiError ? (add.error.status === 409 ? "This topic already exists." : add.error.message) : add.error ? "Could not add the topic." : null;

  return (
    <Card>
      <CardBody>
        <SectionHeading title="Topics" description="Authors tag submissions with topics; PC members declare expertise in them, which helps assign reviewers." />
        <form
          className="flex flex-col gap-2 sm:flex-row sm:items-end"
          onSubmit={(e) => {
            e.preventDefault();
            if (name.trim()) add.mutate(name.trim());
          }}
        >
          <Field label="New topic" className="flex-1" value={name} onChange={(e) => setName(e.target.value)} error={addError ?? undefined} placeholder="e.g. Machine learning" />
          <Button type="submit" variant="secondary" loading={add.isPending} disabled={!name.trim()} className={addError ? "sm:mb-7" : undefined}>
            <Plus className="size-4" aria-hidden /> Add topic
          </Button>
        </form>
        {s.topics.length === 0 ? (
          <p className="mt-4 flex items-center gap-2 text-sm text-muted">
            <Tag className="size-4" aria-hidden /> No topics yet.
          </p>
        ) : (
          <ul className="mt-4 flex flex-wrap gap-2">
            {s.topics.map((t) => (
              <li key={t.id} className="inline-flex items-center gap-1 rounded-full border border-line bg-surface py-1 pl-3 pr-1 text-sm">
                {t.name}
                <button
                  type="button"
                  onClick={() => setDeleting(t)}
                  className="rounded-full p-1 text-muted hover:bg-danger-soft hover:text-danger"
                  aria-label={`Delete topic ${t.name}`}
                >
                  <X className="size-3.5" />
                </button>
              </li>
            ))}
          </ul>
        )}
      </CardBody>
      <ConfirmDialog
        open={!!deleting}
        onClose={() => {
          setDeleting(null);
          del.reset();
        }}
        onConfirm={() => deleting && del.mutate(deleting.id)}
        title="Delete topic?"
        confirmLabel="Delete topic"
        danger
        loading={del.isPending}
      >
        {del.error && <Alert kind="error">{del.error.message}</Alert>}
        <p>
          Delete <strong>{deleting?.name}</strong>? It is removed from submissions and from PC members' expertise.
        </p>
      </ConfirmDialog>
    </Card>
  );
}

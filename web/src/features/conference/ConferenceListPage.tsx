import { useQuery } from "@tanstack/react-query";
import { Library } from "lucide-react";
import { PageHeader } from "@/components/ui/page-header";
import { PageSpinner } from "@/components/ui/spinner";
import { EmptyState } from "@/components/ui/empty-state";
import { CardGrid, ConferenceCard, QueryError, sortForCfp } from "./components";
import { publicConferencesQuery } from "./queries";

export function ConferenceListPage() {
  const q = useQuery(publicConferencesQuery);
  return (
    <div className="space-y-6">
      <PageHeader title="Conferences" description="Calls for papers and conferences hosted on LibreChair." />
      {q.isPending ? (
        <PageSpinner />
      ) : q.isError ? (
        <QueryError error={q.error} />
      ) : q.data.length === 0 ? (
        <EmptyState icon={<Library />} title="No conferences yet">
          Public conferences will be listed here once their organisers open them.
        </EmptyState>
      ) : (
        <CardGrid>
          {sortForCfp(q.data).map((c) => (
            <ConferenceCard key={c.id} conf={c} />
          ))}
        </CardGrid>
      )}
    </div>
  );
}

/** Compact list of open calls, used on the home page. */
export function OpenCallsSection({ title = "Open calls for papers" }: { title?: string }) {
  const q = useQuery(publicConferencesQuery);
  const list = q.data ? sortForCfp(q.data.filter((c) => c.isSubmissionOpen)).slice(0, 6) : [];
  return (
    <section className="space-y-4">
      <h2 className="text-2xl font-semibold">{title}</h2>
      {q.isPending ? (
        <p className="text-sm text-muted">Loading…</p>
      ) : q.isError ? (
        <QueryError error={q.error} />
      ) : list.length === 0 ? (
        <EmptyState title="No open calls right now">Check back soon — new calls for papers appear here as soon as they open.</EmptyState>
      ) : (
        <CardGrid>
          {list.map((c) => (
            <ConferenceCard key={c.id} conf={c} />
          ))}
        </CardGrid>
      )}
    </section>
  );
}

import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { Inbox } from "lucide-react";
import { call, client, type Schemas } from "@/lib/api";
import { formatDayRange, formatTimestamp } from "@/lib/dates";
import { Badge, type BadgeTone } from "@/components/ui/badge";
import { Card } from "@/components/ui/card";
import { EmptyState } from "@/components/ui/empty-state";
import { PageHeader } from "@/components/ui/page-header";
import { PageSpinner } from "@/components/ui/spinner";
import { Tabs } from "@/components/ui/tabs";
import { QueryError } from "@/features/conference/components";
import { keys } from "@/features/conference/queries";

export type RequestStatus = Schemas["ConfRequest"]["status"];
export type RequestTab = RequestStatus | "all";

export const requestTone: Record<RequestStatus, BadgeTone> = { pending: "accent", approved: "success", rejected: "danger" };
export const requestLabel: Record<RequestStatus, string> = { pending: "Pending", approved: "Approved", rejected: "Rejected" };

export function RequestsListPage() {
  const { status } = useSearch({ from: "/admin/requests" });
  const navigate = useNavigate({ from: "/admin/requests" });
  const q = useQuery({
    queryKey: [...keys.adminRequests, status],
    queryFn: () => call(client.GET("/api/admin/conference-requests", { params: { query: status === "all" ? {} : { status } } })),
  });

  return (
    <div className="space-y-6">
      <PageHeader eyebrow="Site administration" title="Conference requests" description="Review requests to host a conference on this LibreChair site." />
      <Link to="/admin/users" className="inline-block text-sm font-medium text-brand hover:underline">User directory →</Link>
      <Tabs<RequestTab>
        label="Filter by status"
        value={status}
        onChange={(v) => navigate({ search: { status: v } })}
        items={[
          { value: "pending", label: "Pending" },
          { value: "approved", label: "Approved" },
          { value: "rejected", label: "Rejected" },
          { value: "all", label: "All" },
        ]}
      />
      {q.isPending ? (
        <PageSpinner />
      ) : q.isError ? (
        <QueryError error={q.error} />
      ) : q.data.length === 0 ? (
        <EmptyState icon={<Inbox />} title={status === "pending" ? "No pending requests" : "Nothing here"}>
          {status === "pending" ? "New requests will appear here. Site admins are also notified by email." : "No requests match this filter."}
        </EmptyState>
      ) : (
        <Card className="divide-y divide-line">
          {q.data.map((r) => (
            <Link
              key={r.id}
              to="/admin/requests/$requestId"
              params={{ requestId: r.id }}
              className="flex flex-wrap items-start justify-between gap-3 px-5 py-4 hover:bg-paper"
            >
              <div className="min-w-0">
                <p className="font-medium">
                  <span className="font-serif text-accent">{r.acronym}</span> · {r.name}
                </p>
                <p className="mt-0.5 text-sm text-muted">
                  {r.requestedBy.firstName} {r.requestedBy.lastName}
                  {r.requestedBy.affiliation && `, ${r.requestedBy.affiliation}`} · {formatDayRange(r.startDate, r.endDate)} · {r.location}
                </p>
              </div>
              <div className="flex flex-col items-end gap-1">
                <Badge tone={requestTone[r.status]}>{requestLabel[r.status]}</Badge>
                <span className="text-xs text-muted">{formatTimestamp(r.createdAt)}</span>
              </div>
            </Link>
          ))}
        </Card>
      )}
    </div>
  );
}

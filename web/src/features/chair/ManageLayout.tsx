import { createContext, useContext } from "react";
import { Link, Outlet, useParams } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { ArrowLeft, Award, FileBadge, Gavel, Mail, ClipboardCheck, CopyPlus, ExternalLink, FileText, LayoutDashboard, ListTree, Lock, Settings2, Sparkles, UserCheck, Users } from "lucide-react";
import { useMe } from "@/lib/auth";
import { ApiError, type Schemas } from "@/lib/api";
import { Alert } from "@/components/ui/alert";
import { PageSpinner } from "@/components/ui/spinner";
import { StatusBadge } from "@/features/conference/components";
import { settingsQuery } from "@/features/conference/queries";

const Ctx = createContext<Schemas["ConfSettings"] | null>(null);

/** Settings of the conference being managed (loaded by ManageLayout). */
export function useManaged(): Schemas["ConfSettings"] {
  const s = useContext(Ctx);
  if (!s) throw new Error("useManaged outside ManageLayout");
  return s;
}

export function useManagedSlug() {
  return useParams({ from: "/conferences/$slug/manage" }).slug;
}

// `path` is relative to /conferences/$slug/manage. Links are built as plain strings so new
// entries do not depend on the routes being registered in the typed route tree yet.
const nav = [
  { path: "", label: "Overview", icon: LayoutDashboard, exact: true },
  { path: "settings", label: "Settings", icon: Settings2 },
  { path: "tracks", label: "Tracks & topics", icon: ListTree },
  { path: "committee", label: "Committee", icon: Users },
  { path: "submissions", label: "Submissions", icon: FileText },
  { path: "assignments", label: "Assignments", icon: UserCheck },
  { path: "reviews", label: "Reviews", icon: ClipboardCheck },
  { path: "ai", label: "AI assistant", icon: Sparkles },
  { path: "decisions", label: "Decisions", icon: Gavel },
  { path: "presented", label: "Presented & certificates", icon: Award },
  { path: "documents", label: "Documents", icon: FileBadge },
  { path: "emails", label: "Emails", icon: Mail },
  { path: "clone", label: "Next edition", icon: CopyPlus },
] as const;

function manageHref(slug: string, path: string) {
  return `/conferences/${encodeURIComponent(slug)}/manage${path ? `/${path}` : ""}`;
}

export function ManageLayout() {
  const slug = useManagedSlug();
  const me = useMe();
  const q = useQuery(settingsQuery(slug));

  if (q.isPending) return <PageSpinner />;
  if (q.isError) {
    const status = q.error instanceof ApiError ? q.error.status : 0;
    return (
      <div className="mx-auto max-w-lg py-12 text-center">
        <div className="mx-auto mb-4 grid size-12 place-items-center rounded-full bg-brand-soft text-brand">
          <Lock className="size-6" aria-hidden />
        </div>
        <h1 className="text-2xl font-semibold">
          {status === 403 ? "You are not a chair of this conference" : status === 404 ? "Conference not found" : "Could not load the conference"}
        </h1>
        <p className="mt-2 text-muted">
          {status === 403
            ? "Only the conference chairs can open its management area. Ask a chair to invite you if you should have access."
            : status === 404
              ? `There is no conference at “${slug}”.`
              : q.error.message}
        </p>
        <div className="mt-6 flex justify-center gap-4 text-sm">
          {status === 403 && (
            <Link to="/conferences/$slug" params={{ slug }} className="font-medium text-brand hover:underline">
              Public page
            </Link>
          )}
          <Link to="/" className="font-medium text-brand hover:underline">
            Go home
          </Link>
        </div>
      </div>
    );
  }

  const s = q.data;
  return (
    <Ctx.Provider value={s}>
      <div className="space-y-6">
        <div className="flex flex-wrap items-start justify-between gap-3 border-b border-line pb-5">
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2">
              <span className="font-serif text-sm font-semibold tracking-wide text-accent">{s.acronym}</span>
              <StatusBadge status={s.status} />
              <span className="text-xs uppercase tracking-wide text-muted">Chair area</span>
            </div>
            <h1 className="mt-1 break-words text-2xl font-semibold sm:text-3xl">{s.name}</h1>
          </div>
          <Link to="/conferences/$slug" params={{ slug }} className="inline-flex items-center gap-1 text-sm font-medium text-brand hover:underline">
            Public page <ExternalLink className="size-3.5" aria-hidden />
          </Link>
        </div>
        {s.status === "draft" && <Alert kind="info">This conference is a draft: it is not visible to the public. Change the phase to “Open for submissions” when you are ready.</Alert>}
        <div className="grid gap-6 md:grid-cols-[13rem_1fr]">
          <nav aria-label="Conference management" className="-mx-4 overflow-x-auto px-4 md:mx-0 md:px-0">
            <ul className="flex gap-1 md:sticky md:top-4 md:flex-col">
              {nav.map(({ path, label, icon: Icon, ...rest }) => (
                <li key={path}>
                  <Link
                    to={manageHref(slug, path)}
                    activeOptions={{ exact: "exact" in rest }}
                    className="flex items-center gap-2 whitespace-nowrap rounded-md px-3 py-2 text-sm text-muted hover:bg-brand-soft hover:text-ink"
                    activeProps={{ className: "bg-brand-soft font-medium text-brand" }}
                  >
                    <Icon className="size-4 shrink-0" aria-hidden />
                    {label}
                  </Link>
                </li>
              ))}
              {me?.isSiteAdmin && (
                <li>
                  <Link to="/admin/users" className="flex items-center gap-2 whitespace-nowrap rounded-md px-3 py-2 text-sm text-muted hover:bg-brand-soft hover:text-ink">
                    <Users className="size-4 shrink-0" aria-hidden /> User directory
                  </Link>
                </li>
              )}
            </ul>
          </nav>
          <div className="min-w-0">
            <Outlet />
          </div>
        </div>
        <Link to="/" className="inline-flex items-center gap-1 text-sm text-muted hover:text-ink md:hidden">
          <ArrowLeft className="size-4" /> Home
        </Link>
      </div>
    </Ctx.Provider>
  );
}

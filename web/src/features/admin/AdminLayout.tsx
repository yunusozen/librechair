import { Link, Outlet } from "@tanstack/react-router";
import { Inbox, Users } from "lucide-react";

export function AdminLayout() {
  return (
    <div className="grid gap-6 md:grid-cols-[13rem_1fr]">
      <nav aria-label="Site administration" className="-mx-4 overflow-x-auto px-4 md:mx-0 md:px-0">
        <ul className="flex gap-1 md:sticky md:top-4 md:flex-col">
          <li>
            <Link to="/admin/requests" search={{ status: "pending" }} activeOptions={{ includeSearch: false }} className="flex items-center gap-2 whitespace-nowrap rounded-md px-3 py-2 text-sm text-muted hover:bg-brand-soft hover:text-ink" activeProps={{ className: "bg-brand-soft font-medium text-brand" }}>
              <Inbox className="size-4 shrink-0" aria-hidden /> Conference requests
            </Link>
          </li>
          <li>
            <Link to="/admin/users" className="flex items-center gap-2 whitespace-nowrap rounded-md px-3 py-2 text-sm text-muted hover:bg-brand-soft hover:text-ink" activeProps={{ className: "bg-brand-soft font-medium text-brand" }}>
              <Users className="size-4 shrink-0" aria-hidden /> All site users
            </Link>
          </li>
        </ul>
      </nav>
      <div className="min-w-0"><Outlet /></div>
    </div>
  );
}

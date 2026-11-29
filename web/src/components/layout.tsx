import { useState, type ReactNode } from "react";
import { Link, Outlet, useNavigate } from "@tanstack/react-router";
import { useQueryClient } from "@tanstack/react-query";
import { ChevronDown, LogOut, UserRound } from "lucide-react";
import { call, client } from "@/lib/api";
import { useMe } from "@/lib/auth";

export function AppLayout() {
  return (
    <div className="flex min-h-screen flex-col">
      <TopBar />
      <main className="mx-auto w-full max-w-6xl flex-1 px-4 py-8 sm:px-6">
        <Outlet />
      </main>
      <footer className="border-t border-line py-6 text-center text-xs text-muted">
        LibreChair · open-source conference management
      </footer>
    </div>
  );
}

function TopBar() {
  const me = useMe();
  return (
    <header className="border-b border-line bg-surface/80 backdrop-blur">
      <div className="mx-auto flex h-14 max-w-6xl items-center justify-between px-4 sm:px-6">
        <Link to="/" className="flex shrink-0 items-center gap-2">
          <span className="grid size-7 place-items-center rounded-md bg-brand font-serif text-sm text-white">L</span>
          <span className="hidden font-serif text-lg font-semibold tracking-tight min-[400px]:inline">LibreChair</span>
        </Link>
        <nav className="flex items-center gap-1 text-sm">
          <NavLink to="/conferences">Conferences</NavLink>
          {me?.isSiteAdmin && <NavLink to="/admin/requests">Admin</NavLink>}
          {me ? (
            <UserMenu name={`${me.firstName} ${me.lastName}`} />
          ) : (
            <>
              <NavLink to="/login">Sign in</NavLink>
              <Link to="/signup" className="ml-1 whitespace-nowrap rounded-md bg-brand px-3 py-1.5 font-medium text-white hover:bg-brand-hover">
                Create account
              </Link>
            </>
          )}
        </nav>
      </div>
    </header>
  );
}

function NavLink({ to, children }: { to: string; children: ReactNode }) {
  return (
    <Link to={to} className="whitespace-nowrap rounded-md px-2 py-1.5 text-muted hover:bg-brand-soft sm:px-3 hover:text-ink" activeProps={{ className: "text-ink" }}>
      {children}
    </Link>
  );
}

function UserMenu({ name }: { name: string }) {
  const [open, setOpen] = useState(false);
  const qc = useQueryClient();
  const navigate = useNavigate();
  const logout = async () => {
    await call(client.POST("/api/auth/logout"));
    qc.clear();
    qc.setQueryData(["me"], null);
    navigate({ to: "/login" });
  };
  return (
    <div className="relative" onBlur={(e) => !e.currentTarget.contains(e.relatedTarget) && setOpen(false)}>
      <button
        onClick={() => setOpen((o) => !o)}
        aria-expanded={open}
        className="flex items-center gap-2 rounded-md px-2.5 py-1.5 hover:bg-brand-soft"
      >
        <span className="grid size-7 place-items-center rounded-full bg-brand-soft text-xs font-semibold text-brand">
          {name.split(" ").map((p) => p[0]).slice(0, 2).join("")}
        </span>
        <span className="hidden max-w-40 truncate sm:inline">{name}</span>
        <ChevronDown className="size-4 text-muted" />
      </button>
      {open && (
        <div className="absolute right-0 z-20 mt-1 w-48 overflow-hidden rounded-md border border-line bg-surface py-1 shadow-lg">
          <Link to="/account" onClick={() => setOpen(false)} className="flex items-center gap-2 px-3 py-2 hover:bg-paper">
            <UserRound className="size-4 text-muted" /> Account
          </Link>
          <button onClick={logout} className="flex w-full items-center gap-2 px-3 py-2 text-left hover:bg-paper">
            <LogOut className="size-4 text-muted" /> Sign out
          </button>
        </div>
      )}
    </div>
  );
}

/** Centered narrow column for auth pages. */
export function AuthShell({ title, subtitle, children, footer }: { title: string; subtitle?: ReactNode; children: ReactNode; footer?: ReactNode }) {
  return (
    <div className="mx-auto w-full max-w-md pt-4 sm:pt-10">
      <div className="mb-6 text-center">
        <h1 className="text-3xl font-semibold">{title}</h1>
        {subtitle && <p className="mt-2 text-sm text-muted">{subtitle}</p>}
      </div>
      <div className="rounded-xl border border-line bg-surface p-6 shadow-[0_1px_2px_rgba(22,32,46,0.04)] sm:p-8">{children}</div>
      {footer && <div className="mt-5 text-center text-sm text-muted">{footer}</div>}
    </div>
  );
}

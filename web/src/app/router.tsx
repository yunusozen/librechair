import { createRootRouteWithContext, createRoute, createRouter, Link, redirect } from "@tanstack/react-router";
import type { QueryClient } from "@tanstack/react-query";
import { z } from "zod";
import { meQuery } from "@/lib/auth";
import { AppLayout } from "@/components/layout";
import { PageSpinner } from "@/components/ui/spinner";
import { HomePage } from "@/features/home/HomePage";
import { LoginPage } from "@/features/auth/LoginPage";
import { SignupPage } from "@/features/auth/SignupPage";
import { VerifyEmailPage } from "@/features/auth/VerifyEmailPage";
import { ForgotPasswordPage } from "@/features/auth/ForgotPasswordPage";
import { ResetPasswordPage } from "@/features/auth/ResetPasswordPage";
import { AccountPage } from "@/features/auth/AccountPage";

type Ctx = { queryClient: QueryClient };

const rootRoute = createRootRouteWithContext<Ctx>()({
  component: AppLayout,
  beforeLoad: ({ context }) => context.queryClient.ensureQueryData(meQuery),
  pendingComponent: PageSpinner,
  notFoundComponent: () => (
    <div className="py-20 text-center">
      <h1 className="text-3xl font-semibold">Page not found</h1>
      <Link to="/" className="mt-4 inline-block text-brand hover:underline">
        Go home
      </Link>
    </div>
  ),
});

/** Redirects anonymous users to /login, preserving where they wanted to go. */
const requireAuth = async ({ context, location }: { context: Ctx; location: { href: string } }) => {
  const me = await context.queryClient.ensureQueryData(meQuery);
  if (!me) throw redirect({ to: "/login", search: { redirect: location.href } });
};

/** Signed-in users skip the auth pages. */
const guestOnly = async ({ context }: { context: Ctx }) => {
  if (await context.queryClient.ensureQueryData(meQuery)) throw redirect({ to: "/" });
};

const tokenSearch = z.object({ token: z.string().optional() });

const routes = [
  createRoute({ getParentRoute: () => rootRoute, path: "/", component: HomePage }),
  createRoute({
    getParentRoute: () => rootRoute,
    path: "/login",
    validateSearch: z.object({ redirect: z.string().optional() }),
    beforeLoad: guestOnly,
    component: LoginPage,
  }),
  createRoute({ getParentRoute: () => rootRoute, path: "/signup", beforeLoad: guestOnly, component: SignupPage }),
  createRoute({ getParentRoute: () => rootRoute, path: "/verify-email", validateSearch: tokenSearch, component: VerifyEmailPage }),
  createRoute({ getParentRoute: () => rootRoute, path: "/forgot-password", component: ForgotPasswordPage }),
  createRoute({ getParentRoute: () => rootRoute, path: "/reset-password", validateSearch: tokenSearch, component: ResetPasswordPage }),
  createRoute({ getParentRoute: () => rootRoute, path: "/account", beforeLoad: requireAuth, component: AccountPage }),
];

export function makeRouter(queryClient: QueryClient) {
  return createRouter({
    routeTree: rootRoute.addChildren(routes),
    context: { queryClient },
    defaultPreload: "intent",
    scrollRestoration: true,
  });
}

declare module "@tanstack/react-router" {
  interface Register {
    router: ReturnType<typeof makeRouter>;
  }
}

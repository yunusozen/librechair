import { createRootRouteWithContext, createRoute, createRouter, lazyRouteComponent, Link, redirect } from "@tanstack/react-router";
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
import { ConferenceListPage } from "@/features/conference/ConferenceListPage";
import { ConferencePage } from "@/features/conference/ConferencePage";
import { RequestConferencePage } from "@/features/conference/RequestConferencePage";
import { InvitationPage } from "@/features/conference/InvitationPage";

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

/** Site administrators only; everyone else goes home. */
const requireSiteAdmin = async ({ context, location }: { context: Ctx; location: { href: string } }) => {
  const me = await context.queryClient.ensureQueryData(meQuery);
  if (!me) throw redirect({ to: "/login", search: { redirect: location.href } });
  if (!me.isSiteAdmin) throw redirect({ to: "/" });
};

const tokenSearch = z.object({ token: z.string().optional() });

// Chair area (lazy-loaded): /conferences/$slug/manage/...
const manageRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/conferences/$slug/manage",
  beforeLoad: requireAuth,
  component: lazyRouteComponent(() => import("@/features/chair/ManageLayout"), "ManageLayout"),
});
const manageChildren = [
  createRoute({
    getParentRoute: () => manageRoute,
    path: "/",
    component: lazyRouteComponent(() => import("@/features/chair/OverviewPage"), "OverviewPage"),
  }),
  createRoute({
    getParentRoute: () => manageRoute,
    path: "settings",
    component: lazyRouteComponent(() => import("@/features/chair/SettingsPage"), "SettingsPage"),
  }),
  createRoute({
    getParentRoute: () => manageRoute,
    path: "tracks",
    component: lazyRouteComponent(() => import("@/features/chair/TracksPage"), "TracksPage"),
  }),
  createRoute({
    getParentRoute: () => manageRoute,
    path: "directory",
    component: lazyRouteComponent(() => import("@/features/chair/DirectoryPage"), "DirectoryPage"),
  }),
  createRoute({
    getParentRoute: () => manageRoute,
    path: "committee",
    component: lazyRouteComponent(() => import("@/features/chair/CommitteePage"), "CommitteePage"),
  }),
  createRoute({
    getParentRoute: () => manageRoute,
    path: "submissions",
    component: lazyRouteComponent(() => import("@/features/submission/ChairSubmissionsPage"), "ChairSubmissionsPage"),
  }),
  createRoute({
    getParentRoute: () => manageRoute,
    path: "assignments",
    component: lazyRouteComponent(() => import("@/features/chair/AssignmentsPage"), "AssignmentsPage"),
  }),
  createRoute({
    getParentRoute: () => manageRoute,
    path: "reviews",
    component: lazyRouteComponent(() => import("@/features/chair/ReviewsOverviewPage"), "ReviewsOverviewPage"),
  }),
  createRoute({
    getParentRoute: () => manageRoute,
    path: "reviews/$submissionId",
    component: lazyRouteComponent(() => import("@/features/chair/PaperReviewsPage"), "PaperReviewsPage"),
  }),
  createRoute({
    getParentRoute: () => manageRoute,
    path: "ai",
    component: lazyRouteComponent(() => import("@/features/chair/AiAssistantPage"), "AiAssistantPage"),
  }),
  createRoute({
    getParentRoute: () => manageRoute,
    path: "format-check",
    component: lazyRouteComponent(() => import("@/features/chair/format/FormatCheckPage"), "FormatCheckPage"),
  }),
  createRoute({
    getParentRoute: () => manageRoute,
    path: "decisions",
    component: lazyRouteComponent(() => import("@/features/chair/decisions/DecisionsPage"), "DecisionsPage"),
  }),
  createRoute({
    getParentRoute: () => manageRoute,
    path: "presented",
    component: lazyRouteComponent(() => import("@/features/chair/decisions/PresentedPage"), "PresentedPage"),
  }),
  createRoute({
    getParentRoute: () => manageRoute,
    path: "documents",
    component: lazyRouteComponent(() => import("@/features/chair/documents"), "DocumentsPage"),
  }),
  createRoute({
    getParentRoute: () => manageRoute,
    path: "emails",
    component: lazyRouteComponent(() => import("@/features/chair/emails"), "EmailsPage"),
  }),
  createRoute({
    getParentRoute: () => manageRoute,
    path: "clone",
    component: lazyRouteComponent(() => import("@/features/chair/ClonePage"), "ClonePage"),
  }),
];

const adminRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/admin",
  beforeLoad: requireSiteAdmin,
  component: lazyRouteComponent(() => import("@/features/admin/AdminLayout"), "AdminLayout"),
});
const adminChildren = [
  createRoute({ getParentRoute: () => adminRoute, path: "users", component: lazyRouteComponent(() => import("@/features/admin/UsersPage"), "UsersPage") }),
  createRoute({
    getParentRoute: () => adminRoute,
    path: "requests",
    validateSearch: z.object({ status: z.enum(["pending", "approved", "rejected", "all"]).catch("pending").default("pending") }),
    component: lazyRouteComponent(() => import("@/features/admin/RequestsListPage"), "RequestsListPage"),
  }),
  createRoute({ getParentRoute: () => adminRoute, path: "requests/$requestId", component: lazyRouteComponent(() => import("@/features/admin/RequestDetailPage"), "RequestDetailPage") }),
];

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
  createRoute({
    getParentRoute: () => rootRoute,
    path: "/unsubscribe/$token",
    component: lazyRouteComponent(() => import("@/features/public/UnsubscribePage"), "UnsubscribePage"),
  }),

  // Conferences (public + signed-in)
  createRoute({ getParentRoute: () => rootRoute, path: "/conferences", component: ConferenceListPage }),
  createRoute({ getParentRoute: () => rootRoute, path: "/conferences/new-request", beforeLoad: requireAuth, component: RequestConferencePage }),
  createRoute({ getParentRoute: () => rootRoute, path: "/conferences/$slug", component: ConferencePage }),
  createRoute({
    getParentRoute: () => rootRoute,
    path: "/conferences/$slug/submit",
    beforeLoad: requireAuth,
    component: lazyRouteComponent(() => import("@/features/submission/SubmitPage"), "SubmitPage"),
  }),
  createRoute({
    getParentRoute: () => rootRoute,
    path: "/conferences/$slug/review",
    beforeLoad: requireAuth,
    validateSearch: z.object({ tab: z.enum(["assignments", "bidding"]).optional() }),
    component: lazyRouteComponent(() => import("@/features/review/ReviewerHomePage"), "ReviewerHomePage"),
  }),
  createRoute({
    getParentRoute: () => rootRoute,
    path: "/reviews/$assignmentId",
    beforeLoad: requireAuth,
    component: lazyRouteComponent(() => import("@/features/review/ReviewWorkspacePage"), "ReviewWorkspacePage"),
  }),
  createRoute({
    getParentRoute: () => rootRoute,
    path: "/verify/$token",
    component: lazyRouteComponent(() => import("@/features/public/VerifyDocumentPage"), "VerifyDocumentPage"),
  }),
  createRoute({
    getParentRoute: () => rootRoute,
    path: "/submissions/$submissionId",
    beforeLoad: requireAuth,
    component: lazyRouteComponent(() => import("@/features/submission/SubmissionDetailPage"), "SubmissionDetailPage"),
  }),
  createRoute({
    getParentRoute: () => rootRoute,
    path: "/submissions/$submissionId/edit",
    beforeLoad: requireAuth,
    component: lazyRouteComponent(() => import("@/features/submission/EditSubmissionPage"), "EditSubmissionPage"),
  }),
  manageRoute.addChildren(manageChildren),
  createRoute({ getParentRoute: () => rootRoute, path: "/invitations/$token", component: InvitationPage }),

  adminRoute.addChildren(adminChildren),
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

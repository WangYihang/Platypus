import { ReactNode, Suspense, lazy } from "react";
import {
    RouteObject,
    createBrowserRouter,
    useRouteError,
} from "react-router-dom";

import { font, palette } from "./layout/theme";
import RequireAuth from "./layout/RequireAuth";
import ProjectShell from "./layout/ProjectShell";
import Redirect, { Goto } from "./layout/Redirect";
import { DEFAULT_HOST_VIEW, MOVED_PAGES } from "./layout/nav";
import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";

// Every page component is code-split into its own chunk. The app shell
// (RequireAuth + ProjectShell + layout primitives) stays eagerly
// loaded — Suspense below paints a full-viewport spinner while the
// page chunk streams in, which on LAN / same-origin is a 50-200ms blip.
const LoginRoute = lazy(() => import("./routes/LoginRoute"));
const Onboarding = lazy(() => import("./pages/Onboarding"));
const ProjectsLanding = lazy(() => import("./pages/ProjectsLanding"));
const ProjectOverviewRoute = lazy(() => import("./routes/ProjectOverviewRoute"));
const HostsShell = lazy(() => import("./pages/HostsShell"));
const SecurityPage = lazy(() => import("./pages/SecurityPage"));
const SecurityShell = lazy(() => import("./pages/SecurityShell"));
const InspectionsPage = lazy(() => import("./pages/inspections/InspectionsPage"));
const InspectionPage = lazy(() => import("./pages/inspections/InspectionPage"));
const InspectionRunPage = lazy(() => import("./pages/inspections/InspectionRunPage"));
const InventoryShell = lazy(() => import("./pages/InventoryShell"));
const InventorySearchPage = lazy(() => import("./pages/InventorySearchPage"));
const HostComparePage = lazy(() => import("./pages/inventory/HostComparePage"));
const HostsView = lazy(() => import("./pages/fleet/HostsView"));
const MapPanel = lazy(() => import("./pages/fleet/MapPanel"));
const TopologyPanel = lazy(() => import("./pages/fleet/TopologyPanel"));
const ArchivedHostsPage = lazy(() => import("./pages/fleet/ArchivedHostsPage"));
const HostViewRoute = lazy(() => import("./routes/HostViewRoute"));
const AlertsShell = lazy(() => import("./pages/alerts/AlertsShell"));
const AlertsPage = lazy(() => import("./pages/alerts/AlertsPage"));
const AlertRulesPage = lazy(() => import("./pages/alerts/AlertRulesPage"));
const AlertChannelsPage = lazy(() => import("./pages/alerts/AlertChannelsPage"));
const ActivityShell = lazy(() => import("./pages/ActivityShell"));
const SessionsPanel = lazy(() => import("./pages/fleet/SessionsPanel"));
const ActivitiesPage = lazy(() => import("./pages/ActivitiesPage"));
const RecordingsPage = lazy(() => import("./pages/RecordingsPage"));
const TasksPage = lazy(() => import("./pages/tasks/TasksPage"));
const TaskPage = lazy(() => import("./pages/tasks/TaskPage"));
const TransfersPage = lazy(() => import("./pages/TransfersPage"));
const EnrollmentPage = lazy(() => import("./pages/enrollment/EnrollmentPage"));
const ApprovalsPage = lazy(() => import("./pages/ApprovalsPage"));
const InstallPanel = lazy(() => import("./pages/enrollment/install/InstallPanel"));
const PATPanel = lazy(() => import("./pages/enrollment/tokens/PATPanel"));
const SettingsShell = lazy(() => import("./pages/settings/SettingsShell"));
const GeneralSettings = lazy(() => import("./pages/settings/GeneralSettings"));
const ProjectMembers = lazy(() => import("./pages/settings/ProjectMembers"));
const CollectionSettings = lazy(() => import("./pages/settings/CollectionSettings"));
const Preferences = lazy(() => import("./pages/Preferences"));
const Account = lazy(() => import("./pages/Account"));
const ConnectAgentPage = lazy(() => import("./pages/account/agents/ConnectAgentPage"));
const AdminUsers = lazy(() => import("./pages/admin/AdminUsers"));
const MarketplacePage = lazy(() => import("./pages/MarketplacePage"));
const PluginDetailPage = lazy(() => import("./pages/marketplace/PluginDetailPage"));
const AdminSettings = lazy(() => import("./pages/admin/AdminSettings"));
const AdminPluginPublishers = lazy(() => import("./pages/admin/AdminPluginPublishers"));
const AdminAccessControl = lazy(() => import("./pages/admin/AdminAccessControl"));
const AdminServer = lazy(() => import("./pages/admin/AdminServer"));
const AdminLayout = lazy(() => import("./pages/admin/AdminLayout"));
const Servers = lazy(() => import("./pages/Servers"));

// routeFallback is the placeholder each lazy route renders while its
// chunk is fetched. Centred spinner over the main surface so it doesn't
// jank around the sidebar chrome that's already mounted.
function routeFallback(): ReactNode {
    return (
        <StateView state="loading" />
    );
}

// withSuspense wraps a lazy element in a Suspense boundary. Centralising
// the wrapper keeps the route table readable and guarantees every
// code-split page renders the same fallback.
function withSuspense(element: ReactNode): ReactNode {
    return <Suspense fallback={routeFallback()}>{element}</Suspense>;
}

// RootErrorBoundary catches rendering and chunk-loading errors.
// Specifically, it detects "Failed to fetch dynamically imported module"
// (which happens when a new version is deployed and old chunks are gone)
// and reloads the page once to pull the fresh index.html.
function RootErrorBoundary() {
    const error = useRouteError() as Error;

    const isChunkLoadError =
        error?.message?.includes("Failed to fetch dynamically imported module") ||
        error?.message?.includes("Importing a module script failed");

    if (isChunkLoadError) {
        const hasReloaded = sessionStorage.getItem("app-reloaded-on-error");
        if (!hasReloaded) {
            sessionStorage.setItem("app-reloaded-on-error", "true");
            window.location.reload();
            return null;
        }
    }

    // Clear reload flag if we either successfully reloaded (and now have a
    // different error) or if this isn't a chunk error at all.
    sessionStorage.removeItem("app-reloaded-on-error");

    return (
        <div
            style={{
                display: "flex",
                flexDirection: "column",
                alignItems: "center",
                justifyContent: "center",
                height: "100vh",
                width: "100vw",
                background: palette.main,
                color: palette.textPrimary,
                padding: "2rem",
                textAlign: "center",
            }}
        >
            <h1 style={{ marginBottom: "1rem", fontSize: font.size.lg, fontWeight: "bold" }}>
                Unexpected Application Error
            </h1>
            <p style={{ marginBottom: "2rem", color: palette.textMuted, maxWidth: "600px" }}>
                {error?.message || "An unknown error occurred while rendering this page."}
            </p>
            <Button onClick={() => window.location.reload()}>Reload page</Button>
        </div>
    );
}

const PROJECT = "/projects/:projectSlug";

// The route table. What the pages are called and how they are reached is in
// layout/nav.ts, with the addresses that moved.
//
// Exported as data so tests can mount the same routes in memory.
export const routeTree: RouteObject[] = [
    {
        path: "/login",
        element: withSuspense(<LoginRoute />),
        errorElement: <RootErrorBoundary />,
    },
    {
        path: "/onboarding",
        element: withSuspense(<Onboarding />),
        errorElement: <RootErrorBoundary />,
    },
    {
        element: <RequireAuth />,
        errorElement: <RootErrorBoundary />,
        children: [
            { path: "/", element: <Redirect to="/projects" /> },
            {
                // One shell for every page: moving between a project and
                // the server's pages must not close the open terminals.
                element: <ProjectShell />,
                children: [
                    { path: "/projects", element: withSuspense(<ProjectsLanding />) },
                    { path: "/servers", element: withSuspense(<Servers />) },
                    {
                        path: "/admin",
                        element: withSuspense(<AdminLayout />),
                        children: [
                            { index: true, element: <Redirect to="/admin/users" /> },
                            { path: "users", element: withSuspense(<AdminUsers />) },
                            { path: "access-control", element: withSuspense(<AdminAccessControl />) },
                            { path: "settings", element: withSuspense(<AdminSettings />) },
                            { path: "plugin-publishers", element: withSuspense(<AdminPluginPublishers />) },
                            { path: "server", element: withSuspense(<AdminServer />) },
                        ],
                    },
                    { path: "/account/:tab?", element: withSuspense(<Account />) },
                    { path: "/account/ai-agents/connect", element: withSuspense(<ConnectAgentPage />) },
                    { path: "/preferences", element: withSuspense(<Preferences />) },
                    { path: "/marketplace", element: withSuspense(<MarketplacePage />) },
                    { path: "/marketplace/plugins/:pluginID", element: withSuspense(<PluginDetailPage />) },
                    {
                        path: PROJECT,
                        children: [
                            { index: true, element: <Redirect to={`${PROJECT}/overview`} /> },
                            { path: "overview", element: withSuspense(<ProjectOverviewRoute />) },
                            {
                                path: "hosts",
                                element: withSuspense(<HostsShell />),
                                children: [
                                    { index: true, element: withSuspense(<HostsView />) },
                                    {
                                        path: "enrollment",
                                        element: withSuspense(<EnrollmentPage />),
                                        children: [
                                            {
                                                index: true,
                                                element: <Redirect to={`${PROJECT}/hosts/enrollment/approvals`} />,
                                            },
                                            { path: "approvals", element: withSuspense(<ApprovalsPage />) },
                                            { path: "install", element: withSuspense(<InstallPanel />) },
                                            { path: "tokens", element: withSuspense(<PATPanel />) },
                                        ],
                                    },
                                    { path: "topology", element: withSuspense(<TopologyPanel />) },
                                    { path: "map", element: withSuspense(<MapPanel />) },
                                    { path: "archived", element: withSuspense(<ArchivedHostsPage />) },
                                    {
                                        path: ":hostId",
                                        element: <Redirect to={`${PROJECT}/hosts/:hostId/${DEFAULT_HOST_VIEW}`} />,
                                    },
                                    { path: ":hostId/:view", element: withSuspense(<HostViewRoute />) },
                                ],
                            },
                            {
                                path: "alerts",
                                element: withSuspense(<AlertsShell />),
                                children: [
                                    // Opens on what nobody has dealt with; the
                                    // list itself has every state.
                                    { index: true, element: <Redirect to={`${PROJECT}/alerts/list`} query="state=open" /> },
                                    { path: "list", element: withSuspense(<AlertsPage />) },
                                    { path: "rules", element: withSuspense(<AlertRulesPage />) },
                                    { path: "channels", element: withSuspense(<AlertChannelsPage />) },
                                ],
                            },
                            {
                                path: "activity",
                                element: withSuspense(<ActivityShell />),
                                children: [
                                    { index: true, element: <Redirect to={`${PROJECT}/activity/sessions`} /> },
                                    { path: "sessions", element: withSuspense(<SessionsPanel />) },
                                    { path: "events", element: withSuspense(<ActivitiesPage />) },
                                    { path: "tasks", element: withSuspense(<TasksPage />) },
                                    { path: "tasks/:taskId", element: withSuspense(<TaskPage />) },
                                    { path: "recordings", element: withSuspense(<RecordingsPage />) },
                                    { path: "transfers", element: withSuspense(<TransfersPage />) },
                                ],
                            },
                            {
                                path: "security",
                                element: withSuspense(<SecurityShell />),
                                children: [
                                    { index: true, element: withSuspense(<SecurityPage />) },
                                    { path: "inspections", element: withSuspense(<InspectionsPage />) },
                                    { path: "inspections/:inspectionId", element: withSuspense(<InspectionPage />) },
                                    { path: "inspections/runs/:runId", element: withSuspense(<InspectionRunPage />) },
                                ],
                            },
                            {
                                path: "inventory",
                                element: withSuspense(<InventoryShell />),
                                children: [
                                    { index: true, element: withSuspense(<InventorySearchPage />) },
                                    { path: "compare", element: withSuspense(<HostComparePage />) },
                                ],
                            },
                            {
                                path: "settings",
                                element: withSuspense(<SettingsShell />),
                                children: [
                                    { index: true, element: <Redirect to={`${PROJECT}/settings/general`} /> },
                                    { path: "general", element: withSuspense(<GeneralSettings />) },
                                    { path: "members", element: withSuspense(<ProjectMembers />) },
                                    { path: "collection", element: withSuspense(<CollectionSettings />) },
                                ],
                            },
                            ...Object.entries(MOVED_PAGES).map(([from, to]) => ({
                                path: `${from}/*`,
                                element: <Redirect to={`${PROJECT}/${to}`} />,
                            })),
                        ],
                    },
                ],
            },
            // Catch-all → projects landing.
            { path: "*", element: <Goto to="/projects" /> },
        ],
    },
];

export const router = createBrowserRouter(routeTree);

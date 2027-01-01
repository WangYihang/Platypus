import { edition } from "@edition/index";
import {
    Outlet,
    RouteObject,
    matchRoutes,
    useRouteError,
} from "react-router-dom";

import { font, palette } from "./layout/theme";
import RequireAuth from "./layout/RequireAuth";
import LeaveGuard from "./layout/LeaveGuard";
import ProjectShell from "./layout/ProjectShell";
import Redirect, { Goto } from "./layout/Redirect";
import { DEFAULT_HOST_VIEW, MOVED_PAGES } from "./layout/nav";
import { loadHostPage } from "./hosttabs/hostPage";
import { PROTECT } from "@/pages/onboarding/protect";
import { useT } from "@/i18n";
import { page } from "@/components/page";
import Unattended from "@/pages/bigscreen/Unattended";
import { createRouter } from "@/platform/router";
import { Button } from "@/components/ui/button";

// Every page component is code-split into its own chunk. The app shell
// (RequireAuth + ProjectShell + layout primitives) stays eagerly
// loaded — Suspense below paints a full-viewport spinner while the
// page chunk streams in, which on LAN / same-origin is a 50-200ms blip.
const LoginRoute = page(() => import("./routes/LoginRoute"), "login", "onboarding");
const AccountLink = page(() => import("./pages/AccountLink"), "login");
const Onboarding = page(() => import("./pages/Onboarding"), "onboarding");
const ProtectAccount = page(() => import("./pages/onboarding/ProtectAccount"), "account", "login", "onboarding", "statistics");
const ProjectsLanding = page(() => import("./pages/ProjectsLanding"), "overview");
const ProjectOverviewRoute = page(() => import("./routes/ProjectOverviewRoute"), "findings", "hosts", "overview", "plugins", "problems");
const BigScreen = page(() => import("./pages/bigscreen/BigScreen"), "alerts", "bigScreen", "topology");
const Display = page(() => import("./pages/bigscreen/Display"), "alerts", "bigScreen", "topology");
const HostsShell = page(() => import("./pages/HostsShell"), "enrollment", "hosts", "plugins", "prepare");
const SecurityPage = page(() => import("./pages/SecurityPage"), "findings", "security");
const SecurityShell = page(() => import("./pages/SecurityShell"), "security");
const InspectionsPage = page(() => import("./pages/inspections/InspectionsPage"), "inspections");
const InspectionPage = page(() => import("./pages/inspections/InspectionPage"), "inspections");
const InspectionRunPage = page(() => import("./pages/inspections/InspectionRunPage"), "alerts", "findings", "inspections", "inventory");
const InventoryShell = page(() => import("./pages/InventoryShell"), "inventory");
const InventorySearchPage = page(() => import("./pages/InventorySearchPage"), "collected", "inventory", "system");
const BackupsPage = page(() => import("./pages/inventory/backups/BackupsPage"), "backups", "findings", "inventory", "problems");
const VulnerabilitiesPage = page(() => import("./pages/inventory/vulnerabilities/VulnerabilitiesPage"), "problems", "security", "vulnerabilities");
const ProblemsPage = page(() => import("./pages/inventory/ProblemsPage"), "findings", "inventory", "problems", "security");
const FileChangesPage = page(() => import("./pages/inventory/FileChangesPage"), "collected", "inventory");
const NetworkMachinesPage = page(() => import("./pages/inventory/NetworkMachinesPage"), "inventory");
const HostComparePage = page(() => import("./pages/inventory/HostComparePage"), "inventory", "system");
const HostsView = page(() => import("./pages/fleet/HostsView"), "enrollment", "hosts", "plugins", "prepare", "security");
const MapPanel = page(() => import("./pages/fleet/MapPanel"), "hosts", "topology");
const TopologyPanel = page(() => import("./pages/fleet/TopologyPanel"), "hosts", "topology");
const ArchivedHostsPage = page(() => import("./pages/fleet/ArchivedHostsPage"), "hosts");
const AlertsShell = page(() => import("./pages/alerts/AlertsShell"), "alerts");
const AlertsPage = page(() => import("./pages/alerts/AlertsPage"), "alerts", "findings", "host", "inventory");
const AlertRulesPage = page(() => import("./pages/alerts/AlertRulesPage"), "alerts", "findings", "inventory");
const MutesPage = page(() => import("./pages/alerts/mutes/MutesPage"), "alerts", "findings", "inventory");
const AlertChannelsPage = page(() => import("./pages/alerts/AlertChannelsPage"), "alerts");
const ActivityShell = page(() => import("./pages/ActivityShell"), "activities");
const SessionsPanel = page(() => import("./pages/fleet/SessionsPanel"), "hosts");
const ActivitiesPage = page(() => import("./pages/ActivitiesPage"), "activities");
const RecordingsPage = page(() => import("./pages/RecordingsPage"), "recordings");
const TasksPage = page(() => import("./pages/tasks/TasksPage"), "plugins", "tasks");
const TaskPage = page(() => import("./pages/tasks/TaskPage"), "hosts", "plugins", "tasks");
const ScriptsPage = page(() => import("./pages/scripts/ScriptsPage"), "plugins", "scripts", "tasks");
const ReadyScriptsPage = page(() => import("./pages/scripts/ReadyScriptsPage"), "scripts");
const ScriptPage = page(() => import("./pages/scripts/ScriptPage"), "hosts", "plugins", "scripts", "tasks");
const ScriptFormPage = page(() => import("./pages/scripts/ScriptFormPage"), "scripts");
const LogSearchPage = page(() => import("./pages/logs/LogSearchPage"), "logSearch");
const TransfersPage = page(() => import("./pages/TransfersPage"), "transfers");
const EnrollmentPage = page(() => import("./pages/enrollment/EnrollmentPage"));
const ApprovalsPage = page(() => import("./pages/ApprovalsPage"), "enrollment", "hosts");
const InstallPanel = page(() => import("./pages/enrollment/install/InstallPanel"), "enrollment");
const JoinKeysPanel = page(() => import("./pages/enrollment/joinkeys/JoinKeysPanel"), "enrollment");
const PATPanel = page(() => import("./pages/enrollment/tokens/PATPanel"), "enrollment");
const Shared = page(() => import("./pages/Shared"), "share");
const SettingsShell = page(() => import("./pages/settings/SettingsShell"));
const GeneralSettings = page(() => import("./pages/settings/GeneralSettings"), "settings", "host");
const ProjectMembers = page(() => import("./pages/settings/ProjectMembers"), "settings");
const CollectionSettings = page(() => import("./pages/settings/CollectionSettings"), "inventory", "logs", "settings");
const PortForwardingSettings = page(() => import("./pages/settings/PortForwardingSettings"), "tunnels");
const SSHToolsSettings = page(() => import("./pages/settings/SSHToolsSettings"), "sshTools");
const Displays = page(() => import("./pages/settings/Displays"), "settings");
const RemoteDesktopSettings = page(() => import("./pages/settings/RemoteDesktopSettings"), "desktop");
const HelpPage = page(() => import("./pages/help/HelpPage"), "help");
const Preferences = page(() => import("./pages/Preferences"), "notifications", "preferences");
const Account = page(() => import("./pages/Account"), "account");
const TokenPage = page(() => import("./pages/account/tokens/TokenPage"), "access", "account");
const ConnectAgentPage = page(() => import("./pages/account/agents/ConnectAgentPage"), "account");
const AdminUsers = page(() => import("./pages/admin/AdminUsers"), "admin");
const MarketplacePage = page(() => import("./pages/MarketplacePage"), "plugins");
const PluginDetailPage = page(() => import("./pages/marketplace/PluginDetailPage"), "plugins");
const AdminSettings = page(() => import("./pages/admin/AdminSettings"), "admin", "statistics");
const AdminChannels = page(() => import("./pages/admin/AdminChannels"), "alerts");
const AdminActivity = page(() => import("./pages/admin/AdminActivity"), "activities");
const AdminPluginPublishers = page(() => import("./pages/admin/AdminPluginPublishers"), "admin", "plugins");
const AdminAccessControl = page(() => import("./pages/admin/AdminAccessControl"), "admin");
const RolePage = page(() => import("./pages/admin/access-control/RolePage"), "access", "admin");
const AdminProtections = page(() => import("./pages/admin/AdminProtections"), "admin");
const AdminServer = page(() => import("./pages/admin/AdminServer"), "admin", "statistics");
const AdminLayout = page(() => import("./pages/admin/AdminLayout"));
const Servers = page(() => import("./pages/Servers"), "onboarding");

// RootErrorBoundary catches rendering errors. Code that could not be loaded
// does not get here: lazyPart says so in the part's own place.
function RootErrorBoundary() {
    const t = useT();
    const error = useRouteError();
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
                {t("common:crash.title")}
            </h1>
            <p style={{ marginBottom: "2rem", color: palette.textMuted, maxWidth: "600px" }}>
                {(error as Error | undefined)?.message || t("common:crash.why")}
            </p>
            <Button onClick={() => window.location.reload()}>{t("common:missingPart.reload")}</Button>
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
        ...LoginRoute,
        errorElement: <RootErrorBoundary />,
    },
    {
        path: "/link",
        ...AccountLink,
        errorElement: <RootErrorBoundary />,
    },
    ...(edition.publicRoutes ?? []).map((r) => ({ errorElement: <RootErrorBoundary />, ...r }) as RouteObject),
    {
        path: "/display",
        element: <Unattended />,
        children: [{ index: true, ...Display, errorElement: <RootErrorBoundary /> }],
    },
    {
        path: "/onboarding",
        ...Onboarding,
        errorElement: <RootErrorBoundary />,
    },
    {
        element: <RequireAuth />,
        errorElement: <RootErrorBoundary />,
        children: [
            { path: "/", element: <Redirect to="/projects" /> },
            { path: PROTECT, ...ProtectAccount },
            {
                // One shell for every page: moving between a project and
                // the server's pages must not close the open terminals.
                element: <ProjectShell />,
                children: [
                    { path: "/projects", ...ProjectsLanding },
                    { path: "/servers", ...Servers },
                    {
                        path: "/admin",
                        ...AdminLayout,
                        children: [
                            { index: true, element: <Redirect to="/admin/users" /> },
                            { path: "users", ...AdminUsers },
                            { path: "access-control", ...AdminAccessControl },
                            { path: "access-control/new-role", ...RolePage },
                            { path: "access-control/roles/:slug", ...RolePage },
                            { path: "settings", ...AdminSettings },
                            { path: "channels", ...AdminChannels },
                            { path: "activity", ...AdminActivity },
                            { path: "plugin-publishers", ...AdminPluginPublishers },
                            ...(edition.adminRoutes ?? []),
                            { path: "protections", ...AdminProtections },
                            { path: "server", ...AdminServer },
                        ],
                    },
                    { path: "/account/:tab?", ...Account },
                    { path: "/account/tokens/new", ...TokenPage },
                    { path: "/account/tokens/:tokenID", ...TokenPage },
                    { path: "/account/ai-agents/connect", ...ConnectAgentPage },
                    { path: "/preferences", ...Preferences },
                    { path: "/help/*", ...HelpPage },
                    { path: "/marketplace", ...MarketplacePage },
                    { path: "/marketplace/plugins/:pluginID", ...PluginDetailPage },
                    {
                        path: PROJECT,
                        children: [
                            { index: true, element: <Redirect to={`${PROJECT}/overview`} /> },
                            { path: "overview", ...ProjectOverviewRoute },
                            { path: "shared/:id", ...Shared },
                            {
                                path: "hosts",
                                ...HostsShell,
                                children: [
                                    { index: true, ...HostsView },
                                    {
                                        path: "enrollment",
                                        ...EnrollmentPage,
                                        children: [
                                            {
                                                index: true,
                                                element: <Redirect to={`${PROJECT}/hosts/enrollment/approvals`} />,
                                            },
                                            { path: "approvals", ...ApprovalsPage },
                                            { path: "install", ...InstallPanel },
                                            { path: "join-keys", ...JoinKeysPanel },
                                            { path: "tokens", ...PATPanel },
                                        ],
                                    },
                                    { path: "topology", ...TopologyPanel },
                                    { path: "map", ...MapPanel },
                                    { path: "archived", ...ArchivedHostsPage },
                                    {
                                        path: ":hostId",
                                        element: <Redirect to={`${PROJECT}/hosts/:hostId/${DEFAULT_HOST_VIEW}`} />,
                                    },
                                    // ProjectShell shows it: the pages of several hosts can be open.
                                    { path: ":hostId/:view", element: null, handle: { load: loadHostPage } },
                                ],
                            },
                            {
                                path: "alerts",
                                ...AlertsShell,
                                children: [
                                    // Opens on what nobody has dealt with; the
                                    // list itself has every state.
                                    { index: true, element: <Redirect to={`${PROJECT}/alerts/list`} query="state=open" /> },
                                    { path: "list", ...AlertsPage },
                                    { path: "rules", ...AlertRulesPage },
                                    { path: "channels", ...AlertChannelsPage },
                                    { path: "mutes", ...MutesPage },
                                ],
                            },
                            {
                                path: "activity",
                                ...ActivityShell,
                                children: [
                                    { index: true, element: <Redirect to={`${PROJECT}/activity/sessions`} /> },
                                    { path: "sessions", ...SessionsPanel },
                                    { path: "events", ...ActivitiesPage },
                                    { path: "logs", ...LogSearchPage },
                                    { path: "tasks", ...TasksPage },
                                    { path: "tasks/:taskId", ...TaskPage },
                                    { path: "scripts", ...ScriptsPage },
                                    { path: "scripts/ready", ...ReadyScriptsPage },
                                    { path: "scripts/new", ...ScriptFormPage },
                                    { path: "scripts/:scriptId", ...ScriptPage },
                                    { path: "scripts/:scriptId/edit", ...ScriptFormPage },
                                    { path: "recordings", ...RecordingsPage },
                                    { path: "transfers", ...TransfersPage },
                                ],
                            },
                            {
                                path: "security",
                                ...SecurityShell,
                                children: [
                                    { index: true, ...SecurityPage },
                                    { path: "inspections", ...InspectionsPage },
                                    { path: "inspections/:inspectionId", ...InspectionPage },
                                    { path: "inspections/runs/:runId", ...InspectionRunPage },
                                ],
                            },
                            {
                                path: "inventory",
                                ...InventoryShell,
                                children: [
                                    { index: true, ...InventorySearchPage },
                                    { path: "backups", ...BackupsPage },
                                    { path: "compare", ...HostComparePage },
                                    { path: "file-changes", ...FileChangesPage },
                                    { path: "machines", ...NetworkMachinesPage },
                                    { path: "problems", ...ProblemsPage },
                                    { path: "vulnerabilities", ...VulnerabilitiesPage },
                                ],
                            },
                            {
                                path: "settings",
                                ...SettingsShell,
                                children: [
                                    { index: true, element: <Redirect to={`${PROJECT}/settings/general`} /> },
                                    { path: "general", ...GeneralSettings },
                                    { path: "members", ...ProjectMembers },
                                    { path: "collection", ...CollectionSettings },
                                    { path: "port-forwarding", ...PortForwardingSettings },
                                    { path: "remote-desktop", ...RemoteDesktopSettings },
                                    { path: "ssh-tools", ...SSHToolsSettings },
                                    { path: "displays", ...Displays },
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
            // Without the shell: a wall has no use for it.
            { path: `${PROJECT}/screen`, ...BigScreen },
            // Catch-all → projects landing.
            { path: "*", element: <Goto to="/projects" /> },
        ],
    },
];

const guarded: RouteObject[] = [{ element: <><Outlet /><LeaveGuard /></>, children: routeTree }];

export const router = createRouter(guarded);

// fetchPages asks for the chunks of every route at an address together.
// Left to rendering they come one after the other: a page's only once its
// frame is there, and that only once the projects are.
function fetchPages(at: { pathname: string }) {
    const loads = (matchRoutes(router.routes, at) ?? []).flatMap(({ route }) => {
        const handle = route.handle as ReturnType<typeof page>["handle"] | undefined;
        return handle ? [handle.load()] : [];
    });
    // Rendering asks again, and reports a failure.
    fetched = Promise.allSettled(loads);
}
let fetched: Promise<unknown>;
/** Settles when the code of the page that is open is there. */
export const pageCode = () => fetched;
fetchPages(router.state.location);
router.subscribe(({ location }) => fetchPages(location));

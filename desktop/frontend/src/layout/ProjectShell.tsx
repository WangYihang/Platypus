import {
    ReactNode,
    Suspense,
    createContext,
    useCallback,
    useContext,
    useEffect,
    useMemo,
    useRef,
    useState,
} from "react";
import { type UseQueryResult, useQuery } from "@tanstack/react-query";
import { Outlet, useLocation, useMatch, useNavigate } from "react-router-dom";

import { qk } from "../lib/queryKeys";
import { cn } from "../lib/cn";
import { useKeyboardRoom } from "../lib/keyboardRoom";
import { useTerminals } from "../terminal/terminals";

import ServerAddressNotice from "../components/ServerAddressNotice";
import CannotSaveNotice from "../components/CannotSaveNotice";
import StatusBar from "../components/StatusBar";
import { TransfersDrawer, TransfersDrawerProvider } from "../components/TransfersDrawer";
import { Project, listProjects } from "../lib/api";
import { type SessionUser, getSessionUser, getSession } from "../lib/auth";
import { watchHostsOnline } from "../lib/watchHostsOnline";
import { useLiveAlerts } from "../lib/queries/alerts";
import { useLiveHosts } from "@/pages/fleet/fleetPolling";
import { useEarlyHostList } from "../lib/queries/hosts";
import { useLiveBulkTasks } from "../lib/queries/bulkTasks";
import { focusOr } from "@/lib/returnFocus";
import { NOT_OF_PAGE } from "@/lib/refreshPage";
import { useAccess } from "@/lib/useAccess";
import { useT, withTexts } from "@/i18n";
import { lazyPart, asDialog, withoutSpinner } from "@/components/lazyPart";
// The dialogs bring cmdk and the form libraries, so each is fetched when
// it is first opened.
const Dock = withoutSpinner(lazyPart(() => import("../terminal/TerminalDock")));
const CommandPalette = lazyPart(() => import("./CommandPalette"), asDialog);
const AddServerDialog = lazyPart(withTexts(() => import("./AddServerDialog"), "onboarding"), asDialog);
const CreateProjectDialog = lazyPart(() => import("./CreateProjectDialog"), asDialog);
const ShortcutsDialog = lazyPart(withTexts(() => import("./ShortcutsDialog"), "shortcuts"), asDialog);
import HostPages from "@/hosttabs/HostPages";
import HostTabs from "@/hosttabs/HostTabs";
import { SERVERS_HREF } from "./nav";
import TabRow from "./TabRow";
import TopBar from "./TopBar";
import { useProjectSlug, useRouteHost } from "./useRouteHost";
import { useShellShortcuts } from "./useShellShortcuts";

import StateView from "@/components/StateView";

interface ShellState {
    projects: Project[];
    project: Project | null;
    refresh: () => Promise<void>;
    // createProject opens the dialog for a new project.
    createProject: () => void;
    // loading is true while the initial /projects fetch is in flight.
    // Surfaced so routes that render at a loading state (today:
    // ProjectsLanding) can show their own skeleton.
    loading: boolean;
}

const ProjectShellContext = createContext<ShellState | null>(null);

export function useShell(): ShellState {
    const ctx = useContext(ProjectShellContext);
    if (!ctx) throw new Error("useShell outside ProjectShell");
    return ctx;
}

export function useCurrentProject(): Project {
    const { project } = useShell();
    // i18n-ignore: a mistake in the code
    if (!project) throw new Error("useCurrentProject called outside a project route");
    return project;
}

/** ShellOfProject is the shell for a page of another project than the one in the address. */
export function ShellOfProject({ project, children }: { project: Project; children: ReactNode }) {
    const { projects, refresh, createProject, loading } = useShell();
    const value = useMemo(() => ({ projects, project, refresh, createProject, loading }), [projects, project, refresh, createProject, loading]);
    return <ProjectShellContext value={value}>{children}</ProjectShellContext>;
}

// A global admin passes every project check, also on the server's pages.
function useSeesTransfers(user: SessionUser | null, projectID?: string): boolean {
    const mayReadFiles = useAccess(projectID).can("files:read");
    return user?.role === "admin" || mayReadFiles;
}

// ProjectShell is the frame of every signed-in page: the header, the page,
// the terminal dock and the status bar. It owns the project list (one fetch
// for every page) and resolves :projectSlug, so a page inside a project can
// rely on having it. One route mounts it for all pages, so the dock and its
// terminals survive any navigation.
export default function ProjectShell() {
    const slug = useProjectSlug();
    const user = getSessionUser();
    const serverURL = getSession()?.serverURL ?? "";
    // useQuery, not a useCallback fetch triggered by an effect — the
    // pair was a hand-rolled version of this, and it swallowed the
    // error into an empty list, so a failed /projects call looked
    // exactly like an account with no projects.
    const projectsQuery = useQuery({
        queryKey: qk.projects(),
        queryFn: listProjects,
        // Inside a project they are only the switcher's.
        meta: slug ? NOT_OF_PAGE : undefined,
        refetchOnWindowFocus: false,
    });
    // Errors still fall back to an empty list so the shell stays
    // renderable; `loading` below is the query's own state now rather
    // than "data is still null".
    const projects = projectsQuery.isPending ? null : projectsQuery.data ?? [];
    // Kept async because the context type promises a Promise — callers
    // await it to sequence a refresh after a mutation.
    const { refetch } = projectsQuery;
    const refresh = useCallback(async () => {
        await refetch();
    }, [refetch]);

    // Browser desktop notifications for host.online events while the
    // app is open (phase 1; background Web Push is tracked in #442).
    useEffect(() => watchHostsOnline(), []);
    const projectID = projects?.find((p) => p.slug === slug)?.id;
    useLiveBulkTasks(projectID);
    useLiveAlerts(projectID);
    useLiveHosts(projectID);
    useEarlyHostList(projectID);
    const [createOpen, setCreateOpen] = useState(false);
    const createProject = useCallback(() => setCreateOpen(true), []);
    const seesTransfers = useSeesTransfers(user, projectID);

    if (!user) return null;

    const projectList = projects ?? [];
    const project =
        projects && slug
            ? projects.find((p) => p.slug === slug) ?? null
            : null;
    const loading = projects === null;

    return (
        <ProjectShellContext.Provider
            value={{ projects: projectList, project, refresh, createProject, loading }}
        >
            <TransfersDrawerProvider projectID={project?.id} allowed={seesTransfers}>
                <ShellChrome user={user} serverURL={serverURL} refresh={refresh} createOpen={createOpen} setCreateOpen={setCreateOpen}>
                    <ShellContent projectsQuery={projectsQuery} slug={slug} found={project !== null} />
                    <HostPages />
                </ShellChrome>
            </TransfersDrawerProvider>
        </ProjectShellContext.Provider>
    );
}

// ShellContent is the routed page, or why it cannot show.
function ShellContent({
    projectsQuery,
    slug,
    found,
}: {
    projectsQuery: UseQueryResult<Project[]>;
    slug?: string;
    found: boolean;
}) {
    const t = useT();
    // Pages inside a project need the slug resolved first. The others
    // (ProjectsLanding) render during loading, with their own skeleton.
    if (slug && projectsQuery.isPending) return <StateView state="loading" what={t("layout:project.this")} />;
    if (projectsQuery.error && !projectsQuery.data) {
        return (
            <StateView
                state="error"
                what={t("layout:project.yours")}
                error={projectsQuery.error}
                onRetry={projectsQuery.refetch}
            />
        );
    }
    if (slug && !found) {
        return (
            <StateView
                state="empty"
                title={t("layout:project.notFound")}
                description={t("layout:project.notFoundWhy", { slug })}
            />
        );
    }
    return <Outlet />;
}

function ShellChrome({
    user,
    serverURL,
    refresh,
    createOpen,
    setCreateOpen,
    children,
}: {
    user: SessionUser;
    serverURL: string;
    refresh: () => Promise<void>;
    createOpen: boolean;
    setCreateOpen: (open: boolean) => void;
    children: ReactNode;
}) {
    const t = useT();
    const [addOpen, setAddOpen] = useState(false);
    const [paletteOpen, setPaletteOpen] = useState(false);
    const [shortcutsOpen, setShortcutsOpen] = useState(false);
    const showShortcuts = () => setShortcutsOpen(true);
    const navigate = useNavigate();
    const manageServers = useCallback(() => void navigate(SERVERS_HREF), [navigate]);
    // The page of all servers is not in one: no server and no tabs of it.
    const inServer = !useMatch(SERVERS_HREF);
    useShellShortcuts(setPaletteOpen, setShortcutsOpen);
    // Then there is only the terminal.
    const room = useKeyboardRoom();
    return (
        <div className={cn("flex h-dvh flex-col overflow-hidden bg-main text-text-primary", room && "fixed inset-x-0")} style={room && { top: room.top, maxHeight: room.height }}>
            <a
                href="#main"
                onClick={(e) => {
                    // Not a location of its own: keep the URL.
                    e.preventDefault();
                    document.getElementById("main")?.focus();
                }}
                className="sr-only focus:not-sr-only focus:absolute focus:top-3 focus:left-4 focus:z-50 focus:rounded-md focus:bg-brand focus:px-3 focus:py-1.5 focus:font-medium focus:text-brand-fg"
            >
                {t("layout:skip")}
            </a>
            <header className={cn("shrink-0 border-b border-border bg-rail", room && "hidden")}>
                <TopBar
                    user={user}
                    serverURL={serverURL}
                    inServer={inServer}
                    onAddServer={() => setAddOpen(true)}
                    onManageServers={manageServers}
                    onSearch={() => setPaletteOpen(true)}
                    onShortcuts={showShortcuts}
                />
                {inServer && <TabRow />}
                {inServer && <HostTabs />}
            </header>
            <CannotSaveNotice />
            {inServer && <ServerAddressNotice />}
            {/* Also what the transfers drawer covers. */}
            <div className="relative flex min-h-0 flex-1 flex-col">
                <MainColumn>{children}</MainColumn>
                <Dock />
                <TransfersDrawer />
            </div>
            {!room && <StatusBar />}
            <OnceOpened open={paletteOpen}>
                <CommandPalette
                    open={paletteOpen}
                    onOpenChange={setPaletteOpen}
                    onAddServer={() => setAddOpen(true)}
                    onManageServers={manageServers}
                    onShortcuts={showShortcuts}
                />
            </OnceOpened>
            <OnceOpened open={shortcutsOpen}>
                <ShortcutsDialog open={shortcutsOpen} onOpenChange={setShortcutsOpen} />
            </OnceOpened>
            <OnceOpened open={addOpen}>
                <AddServerDialog open={addOpen} onOpenChange={setAddOpen} />
            </OnceOpened>
            <OnceOpened open={createOpen}>
                <CreateProjectDialog
                    open={createOpen}
                    onOpenChange={setCreateOpen}
                    onCreated={() => void refresh()}
                />
            </OnceOpened>
        </div>
    );
}

// OnceOpened mounts a lazy dialog when it first opens, and keeps it: it
// still has to close, and what was typed stays.
function OnceOpened({ open, children }: { open: boolean; children: ReactNode }) {
    const [opened, setOpened] = useState(open);
    if (open && !opened) setOpened(true);
    return opened && <Suspense fallback={null}>{children}</Suspense>;
}

// MainColumn is the page. Its width is capped so lines stay readable on a
// wide display; a host's page has a sidebar at the edge and caps its own
// content. A maximized terminal takes its place.
function MainColumn({ children }: { children: ReactNode }) {
    const { hostID } = useRouteHost();
    const maximized = useTerminals((s) => s.maximized);
    const typing = useKeyboardRoom() !== undefined;
    const { pathname } = useLocation();
    // The link that led here may be gone. After a dialog has closed.
    const shown = useRef(pathname);
    useEffect(() => {
        if (shown.current === pathname) return;
        shown.current = pathname;
        const timer = setTimeout(() => document.activeElement === document.body && focusOr(null));
        return () => clearTimeout(timer);
    }, [pathname]);
    return (
        <main id="main" tabIndex={-1} className={cn("min-h-0 flex-1 overflow-auto outline-none", maximized && "hidden", typing && "invisible h-0 flex-none")}>
            <div
                data-testid="shell-content-frame"
                className={cn("mx-auto flex h-full flex-col", !hostID && "max-w-360")}
            >
                {children}
            </div>
        </main>
    );
}

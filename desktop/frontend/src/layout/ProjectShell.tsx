import {
    ReactNode,
    Suspense,
    createContext,
    useCallback,
    useContext,
    useEffect,
    useRef,
    useState,
} from "react";
import { type UseQueryResult, useQuery } from "@tanstack/react-query";
import { Outlet, useLocation, useMatch, useNavigate } from "react-router-dom";

import { qk } from "../lib/queryKeys";
import { cn } from "../lib/cn";
import { useTerminals } from "../terminal/terminals";

import StatusBar from "../components/StatusBar";
import TerminalDock from "../terminal/TerminalDock";
import { TransfersDrawer, TransfersDrawerProvider } from "../components/TransfersDrawer";
import { Project, listProjects } from "../lib/api";
import { type SessionUser, getSessionUser, getSession } from "../lib/auth";
import { startHostOnlineNotifications } from "../lib/hostNotifications";
import { useLiveAlerts } from "../lib/queries/alerts";
import { useLiveHosts } from "@/pages/fleet/fleetPolling";
import { useEarlyHostList } from "../lib/queries/hosts";
import { useLiveBulkTasks } from "../lib/queries/bulkTasks";
import { listServers, setActiveServerId } from "../lib/servers";
import { focusOr } from "@/lib/returnFocus";
import { NOT_OF_PAGE } from "@/lib/refreshPage";
import { useAccess } from "@/lib/useAccess";
import { useT, withTexts } from "@/i18n";
import { lazyPart, asDialog } from "@/components/lazyPart";
// The dialogs bring cmdk and the form libraries, so each is fetched when
// it is first opened.
const CommandPalette = lazyPart(() => import("./CommandPalette"), asDialog);
const AddServerDialog = lazyPart(withTexts(() => import("./AddServerDialog"), "onboarding"), asDialog);
const CreateProjectDialog = lazyPart(() => import("./CreateProjectDialog"), asDialog);
import { SERVERS_HREF } from "./nav";
import TabRow from "./TabRow";
import TopBar from "./TopBar";
import { useProjectSlug, useRouteHost } from "./useRouteHost";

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
    const refresh = useCallback(async () => {
        await projectsQuery.refetch();
    }, [projectsQuery]);

    // Browser desktop notifications for host.online events while the
    // app is open (phase 1; background Web Push is tracked in #442).
    useEffect(() => startHostOnlineNotifications(), []);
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
    const navigate = useNavigate();
    const manageServers = useCallback(() => void navigate(SERVERS_HREF), [navigate]);
    // The page of all servers is not in one: no server and no tabs of it.
    const inServer = !useMatch(SERVERS_HREF);
    usePaletteHotkey(setPaletteOpen);
    useServerSwitchHotkeys();
    return (
        <div className="flex h-dvh flex-col overflow-hidden bg-main text-text-primary">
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
            <header className="shrink-0 border-b border-border bg-rail">
                <TopBar
                    user={user}
                    serverURL={serverURL}
                    inServer={inServer}
                    onAddServer={() => setAddOpen(true)}
                    onManageServers={manageServers}
                    onSearch={() => setPaletteOpen(true)}
                />
                {inServer && <TabRow />}
            </header>
            {/* Also what the transfers drawer covers. */}
            <div className="relative flex min-h-0 flex-1 flex-col">
                <MainColumn>{children}</MainColumn>
                <TerminalDock />
                <TransfersDrawer />
            </div>
            <StatusBar />
            <OnceOpened open={paletteOpen}>
                <CommandPalette
                    open={paletteOpen}
                    onOpenChange={setPaletteOpen}
                    onAddServer={() => setAddOpen(true)}
                    onManageServers={manageServers}
                />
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
        <main id="main" tabIndex={-1} className={cn("min-h-0 flex-1 overflow-auto outline-none", maximized && "hidden")}>
            <div
                data-testid="shell-content-frame"
                className={cn("mx-auto flex h-full flex-col", !hostID && "max-w-360")}
            >
                {children}
            </div>
        </main>
    );
}

// Ctrl+K or Cmd+K opens the command palette. In a terminal Ctrl+K is the
// shell's: xterm keeps it.
function usePaletteHotkey(setOpen: (f: (open: boolean) => boolean) => void) {
    useEffect(() => {
        const onKey = (e: KeyboardEvent) => {
            if (!(e.ctrlKey || e.metaKey) || e.shiftKey || e.altKey || e.key.toLowerCase() !== "k") return;
            e.preventDefault();
            setOpen((v) => !v);
        };
        window.addEventListener("keydown", onKey);
        return () => window.removeEventListener("keydown", onKey);
    }, [setOpen]);
}

// Ctrl+1..9 (Cmd+1..9 on Mac desktop builds) jumps to the Nth server
// in the rail. On web Chrome reserves Cmd+1..9 for tab switching —
// Alt+1..9 is the web-mode fallback. Both bindings coexist; the
// keydown handler only fires when the combo is free.
function useServerSwitchHotkeys() {
    useEffect(() => {
        const onKey = (e: KeyboardEvent) => {
            if (e.key < "1" || e.key > "9") return;
            const isMac = /Mac/i.test(navigator.platform);
            const primary = (isMac && e.metaKey) || (!isMac && e.ctrlKey);
            const secondary = e.altKey && !e.ctrlKey && !e.metaKey;
            if (!primary && !secondary) return;
            const server = listServers()[Number(e.key) - 1];
            if (!server) return;
            e.preventDefault();
            setActiveServerId(server.id);
        };
        window.addEventListener("keydown", onKey);
        return () => window.removeEventListener("keydown", onKey);
    }, []);
}

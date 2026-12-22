import {
    ReactNode,
    Suspense,
    createContext,
    lazy,
    useCallback,
    useContext,
    useEffect,
    useState,
} from "react";
import { type UseQueryResult, useQuery } from "@tanstack/react-query";
import { Outlet, useNavigate } from "react-router-dom";
import { toast } from "sonner";

import { qk } from "../lib/queryKeys";
import { cn } from "../lib/cn";
import { useTerminals } from "../terminal/terminals";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";

import StatusBar from "../components/StatusBar";
import TerminalDock from "../terminal/TerminalDock";
import { TransfersDrawer, TransfersDrawerProvider } from "../components/TransfersDrawer";
import { Project, createProject, listProjects } from "../lib/api";
import { type SessionUser, getSessionUser, getSession } from "../lib/auth";
import { startHostOnlineNotifications } from "../lib/hostNotifications";
import { useLiveAlerts } from "../lib/queries/alerts";
import { useLiveHosts } from "@/pages/fleet/fleetPolling";
import { useLiveBulkTasks } from "../lib/queries/bulkTasks";
import { listServers, setActiveServerId } from "../lib/servers";
import { NOT_OF_PAGE } from "@/lib/refreshPage";
import { useAccess } from "@/lib/useAccess";
// CommandPalette + AddServerDialog mount but don't render contents
// until their `open` prop flips true — Cmd+K / "add server" click.
// Code-split them so the always-on shell bundle drops cmdk + the
// form stack + 12 lucide icons. Suspense fallback is null because
// closed dialogs render nothing anyway; the chunk fetches in
// parallel with the dialog's open animation on first use.
const CommandPalette = lazy(() => import("./CommandPalette"));
const AddServerDialog = lazy(() => import("./AddServerDialog"));
import TabRow from "./TabRow";
import TopBar from "./TopBar";
import { projectHref } from "./nav";
import { useProjectSlug, useRouteHost } from "./useRouteHost";

import { Form, FormRow } from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import StateView from "@/components/StateView";
import FormDialog from "@/components/FormDialog";

interface ShellState {
    projects: Project[];
    project: Project | null;
    refresh: () => Promise<void>;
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
            value={{ projects: projectList, project, refresh, loading }}
        >
            <TransfersDrawerProvider projectID={project?.id} allowed={seesTransfers}>
                <ShellChrome user={user} serverURL={serverURL} refresh={refresh}>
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
    // Pages inside a project need the slug resolved first. The others
    // (ProjectsLanding) render during loading, with their own skeleton.
    if (slug && projectsQuery.isPending) return <StateView state="loading" what="the project" />;
    if (projectsQuery.error && !projectsQuery.data) {
        return (
            <StateView
                state="error"
                what="your projects"
                error={projectsQuery.error}
                onRetry={projectsQuery.refetch}
            />
        );
    }
    if (slug && !found) {
        return (
            <StateView
                state="empty"
                title="Project not found"
                description={`No project with slug "${slug}". It may have been deleted, or you may have lost access.`}
            />
        );
    }
    return <Outlet />;
}

function ShellChrome({
    user,
    serverURL,
    refresh,
    children,
}: {
    user: SessionUser;
    serverURL: string;
    refresh: () => Promise<void>;
    children: ReactNode;
}) {
    const [addOpen, setAddOpen] = useState(false);
    const [createOpen, setCreateOpen] = useState(false);
    const [paletteOpen, setPaletteOpen] = useState(false);
    const navigate = useNavigate();
    const manageServers = useCallback(() => void navigate("/servers"), [navigate]);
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
                Skip to content
            </a>
            <header className="shrink-0 border-b border-border bg-rail">
                <TopBar
                    user={user}
                    serverURL={serverURL}
                    onCreateProject={() => setCreateOpen(true)}
                    onAddServer={() => setAddOpen(true)}
                    onManageServers={manageServers}
                    onSearch={() => setPaletteOpen(true)}
                />
                <TabRow />
            </header>
            {/* Also what the transfers drawer covers. */}
            <div className="relative flex min-h-0 flex-1 flex-col">
                <MainColumn>{children}</MainColumn>
                <TerminalDock />
                <TransfersDrawer />
            </div>
            <StatusBar />
            <Suspense fallback={null}>
                <CommandPalette
                    open={paletteOpen}
                    onOpenChange={setPaletteOpen}
                    onAddServer={() => setAddOpen(true)}
                    onManageServers={manageServers}
                />
                <AddServerDialog open={addOpen} onOpenChange={setAddOpen} />
            </Suspense>
            <CreateProjectDialog
                open={createOpen}
                onOpenChange={setCreateOpen}
                onCreated={() => void refresh()}
            />
        </div>
    );
}

function CreateProjectDialog({
    open,
    onOpenChange,
    onCreated,
}: {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    onCreated: () => void;
}) {
    const navigate = useNavigate();
    const projectSchema = z.object({
        name: z.string().min(1, "project name is required"),
        slug: z
            .string()
            .min(1, "slug is required")
            .regex(/^[a-z0-9][a-z0-9_-]{0,62}$/, {
                message: "a-z, 0-9, _ and - only; must start alphanumeric",
            }),
    });
    type FormValues = z.infer<typeof projectSchema>;
    const form = useForm<FormValues>({
        resolver: zodResolver(projectSchema),
        defaultValues: { name: "", slug: "" },
    });

    async function onSubmit(v: FormValues) {
        await createProject(v.name, v.slug);
        toast.success(`Created project ${v.slug}`);
        onOpenChange(false);
        form.reset();
        onCreated();
        // Land inside the new project on Hosts — Overview at zero
        // hosts is uninformative; Hosts is the canonical "now
        // enrol your first agent" surface.
        void navigate(projectHref(v.slug, "hosts"));
    }

    return (
        <Form {...form}>
            <FormDialog
                open={open}
                onOpenChange={(o) => {
                    onOpenChange(o);
                    if (!o) form.reset();
                }}
                title="New project"
                description="Projects scope every resource (hosts, sessions, tokens)."
                submitLabel="Create"
                onSubmit={form.handleSubmit(onSubmit)}
            >
                <FormRow
                    control={form.control}
                    name="name"
                    label="Project name"
                    description="Human-friendly — shown in the top bar."
                >
                    {(field) => <Input autoFocus placeholder="Production" {...field} />}
                </FormRow>
                <FormRow
                    control={form.control}
                    name="slug"
                    label="Slug"
                    description="URL-safe id, unique across projects."
                >
                    {(field) => <Input placeholder="prod" {...field} />}
                </FormRow>
            </FormDialog>
        </Form>
    );
}

// MainColumn is the page. Its width is capped so lines stay readable on a
// wide display; a host's page has a sidebar at the edge and caps its own
// content. A maximized terminal takes its place.
function MainColumn({ children }: { children: ReactNode }) {
    const { hostID } = useRouteHost();
    const maximized = useTerminals((s) => s.maximized);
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
            const idx = Number(e.key) - 1;
            const servers = listServers();
            if (idx < 0 || idx >= servers.length) return;
            e.preventDefault();
            setActiveServerId(servers[idx].id);
        };
        window.addEventListener("keydown", onKey);
        return () => window.removeEventListener("keydown", onKey);
    }, []);
}

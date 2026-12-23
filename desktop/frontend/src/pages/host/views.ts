import type { Access, Permission } from "@/lib/permissions";

// The views of one host: what the sidebar, the command palette and the URL
// know about them. plugins/registry.tsx has the component of each.

export type HostOS = "linux" | "darwin" | "windows";

export const VIEW_GROUPS = [
    "Overview",
    "Files & processes",
    "System",
    "Security & network",
    "Logs & plugins",
] as const;

export interface HostView {
    // The last segment of /hosts/:hostId/:view.
    key: string;
    title: string;
    group: (typeof VIEW_GROUPS)[number];
    // The plugins the view needs: on every OS, or per OS. An OS that is
    // left out does not have the view.
    plugins: readonly string[] | Partial<Record<HostOS, readonly string[]>>;
    // Read from the agent each time, so there is nothing to show while the
    // host is offline; on these OSes only, if it is a list. The other views
    // show what the server stored.
    live?: boolean | readonly HostOS[];
    // Without this permission the view is not offered.
    needs?: Permission;
    // The view says itself what a missing plugin means; the others make
    // way for the install guide.
    explainsMissing?: boolean;
    // OSes whose plugins are not installed by default: there the install
    // guide comes anyway.
    optionalOn?: readonly HostOS[];
    // What is not to be expected on an OS, shown above the view.
    limits?: Partial<Record<HostOS, string>>;
}

const sys = (...names: string[]) => names.map((n) => `com.platypus.sys-${n}`);
const onEachOS = (name: string) => ({
    linux: sys(`${name}-linux`),
    darwin: sys(`${name}-darwin`),
    windows: sys(`${name}-windows`),
});

export const HOST_VIEWS = [
    { key: "info", title: "Info", group: "Overview", plugins: sys("info"), explainsMissing: true },
    { key: "timeline", title: "Timeline", group: "Overview", plugins: [] },
    { key: "usage", title: "Usage", group: "Overview", plugins: [] },
    { key: "reports", title: "Reports", group: "Overview", plugins: [] },

    {
        key: "files",
        title: "Files",
        group: "Files & processes",
        plugins: sys("files-read", "files-write"),
        live: true,
        needs: "files:read",
    },
    {
        key: "processes",
        title: "Processes",
        group: "Files & processes",
        plugins: {
            linux: sys("procs-linux", "process"),
            darwin: sys("procs-darwin", "process"),
            windows: sys("procs-windows", "process"),
        },
        live: true,
    },

    {
        key: "services",
        title: "Services",
        group: "System",
        plugins: { linux: sys("systemd-linux"), darwin: sys("services-darwin"), windows: sys("services-windows") },
        // On Linux the server stores which services failed.
        live: ["darwin", "windows"],
    },
    { key: "packages", title: "Packages", group: "System", plugins: onEachOS("pkg"), live: true },
    {
        key: "package-audit",
        title: "Updates & trust",
        group: "System",
        plugins: { linux: sys("pkg-audit-linux") },
        explainsMissing: true,
    },
    {
        // On macOS launchd runs them: see Services.
        key: "tasks",
        title: "Scheduled tasks",
        group: "System",
        plugins: { linux: sys("cron-linux"), windows: sys("tasks-windows") },
        live: true,
    },
    { key: "users", title: "Users", group: "System", plugins: onEachOS("users"), live: true },
    { key: "disks", title: "Disks", group: "System", plugins: onEachOS("disk"), live: true },
    { key: "disk-space", title: "Disk space", group: "System", plugins: { linux: [] }, needs: "files:read" },
    {
        key: "backups",
        title: "Backups",
        group: "System",
        plugins: { linux: sys("files-read") },
        // It says so for the checks that need the plugin.
        explainsMissing: true,
    },
    { key: "mounts", title: "Mounts", group: "System", plugins: onEachOS("mounts"), live: true },
    {
        key: "containers",
        title: "Containers",
        group: "System",
        plugins: { linux: sys("containers-linux") },
        explainsMissing: true,
    },
    {
        key: "hardware",
        title: "Hardware",
        group: "System",
        plugins: { linux: sys("hardware-linux") },
        explainsMissing: true,
    },
    {
        key: "developer-tools",
        title: "Developer tools",
        group: "System",
        plugins: { linux: sys("devtools-linux") },
        explainsMissing: true,
    },
    {
        key: "repositories",
        title: "Repositories",
        group: "System",
        plugins: { linux: sys("git-repos-linux") },
        explainsMissing: true,
    },
    {
        key: "environment",
        title: "Environment",
        group: "System",
        plugins: onEachOS("env"),
        explainsMissing: true,
        optionalOn: ["darwin", "windows"],
        limits: {
            darwin: "macOS hides the environment of the programs it protects, and does not say where a value with spaces ends.",
            windows: "Windows shows the environment of the machine, of users who are logged in and of the agent, not of other processes.",
        },
    },

    { key: "security", title: "Findings", group: "Security & network", plugins: sys("security") },
    {
        key: "ssh",
        title: "SSH",
        group: "Security & network",
        plugins: { linux: sys("ssh-audit-linux") },
        explainsMissing: true,
    },
    {
        key: "logins",
        title: "Logins",
        group: "Security & network",
        plugins: { linux: sys("logins-linux") },
        explainsMissing: true,
    },
    {
        key: "autostart",
        title: "Autostart",
        group: "Security & network",
        plugins: { linux: sys("autostart-linux") },
        explainsMissing: true,
    },
    {
        key: "file-integrity",
        title: "File integrity",
        group: "Security & network",
        plugins: { linux: sys("files-read") },
        explainsMissing: true,
    },
    {
        key: "credential-files",
        title: "Credential files",
        group: "Security & network",
        plugins: { linux: sys("credential-files-linux") },
        explainsMissing: true,
    },
    {
        key: "network-security",
        title: "Network security",
        group: "Security & network",
        plugins: { linux: sys("net-security-linux") },
        explainsMissing: true,
    },
    { key: "neighbours", title: "Neighbours", group: "Security & network", plugins: { linux: [] } },
    { key: "network", title: "Network", group: "Security & network", plugins: onEachOS("net"), live: true },
    { key: "firewall", title: "Firewall", group: "Security & network", plugins: onEachOS("firewall"), live: true },
    {
        key: "file-caps",
        title: "File capabilities",
        group: "Security & network",
        plugins: { linux: sys("file-caps-linux") },
        live: true,
    },
    { key: "config", title: "Config audit", group: "Security & network", plugins: sys("config-audit") },

    {
        key: "logs",
        title: "Logs",
        group: "Logs & plugins",
        plugins: { linux: sys("journald-linux"), darwin: sys("log-darwin"), windows: sys("log-windows") },
        // The agent's own log is there without the plugin.
        explainsMissing: true,
    },
    {
        key: "history",
        title: "Command history",
        group: "Logs & plugins",
        plugins: onEachOS("command-history"),
        explainsMissing: true,
        optionalOn: ["darwin", "windows"],
        limits: {
            windows: "Only PowerShell keeps a history, without times. It leaves out lines with words such as password or token.",
        },
    },
    { key: "plugins", title: "Plugins", group: "Logs & plugins", plugins: [], live: true },
] as const satisfies readonly HostView[];

export type HostViewKey = (typeof HOST_VIEWS)[number]["key"];

const VIEWS: readonly HostView[] = HOST_VIEWS;

// viewPlugins is what a view needs on an OS, or undefined when the OS does
// not have the view. A host that has not said what it runs (os "") gets
// every view, with the plugins of the first OS.
export function viewPlugins(view: HostView, os: string): readonly string[] | undefined {
    const plugins = view.plugins;
    if (Array.isArray(plugins)) return plugins as readonly string[];
    const byOS = plugins as Partial<Record<string, readonly string[]>>;
    return os === "" ? Object.values(byOS)[0] : byOS[os];
}

// hostViews are the views that a host's OS has and the caller may open.
export function hostViews(os: string, { can }: Pick<Access, "can">): HostView[] {
    return VIEWS.filter((v) => viewPlugins(v, os) && (!v.needs || can(v.needs)));
}

// missingPlugins are the ones a view lacks on this host. Nothing is missing
// while the installed set is unknown (still loading, or not the caller's to
// see).
export function missingPlugins(view: HostView, os: string, installed: ReadonlySet<string> | null): string[] {
    return installed ? (viewPlugins(view, os) ?? []).filter((id) => !installed.has(id)) : [];
}

const uses = (view: HostView, pluginID: string) =>
    (Array.isArray(view.plugins) ? [view.plugins] : Object.values(view.plugins)).some((ids) => ids.includes(pluginID));

// viewsNeedingPlugin says what stops working without a plugin (#463).
export function viewsNeedingPlugin(pluginID: string): string[] {
    return VIEWS.filter((v) => uses(v, pluginID)).map((v) => v.title);
}

// Most views used to be addressed by their plugin.
const OLD_PREFIX = "plugin:";

// The views that became a source of the timeline (#468).
const NOW_IN_TIMELINE: Readonly<Record<string, string>> = { changes: "changes", sessions: "connections" };

// findView is the view of a URL segment. `moved` says the segment is an old
// one, and the view's key the address to use, with `source` as its filter.
export function findView(segment: string): { view?: HostView; moved: boolean; source?: string } {
    const source = Object.hasOwn(NOW_IN_TIMELINE, segment) ? NOW_IN_TIMELINE[segment] : undefined;
    if (source) return { view: VIEWS.find((v) => v.key === "timeline"), moved: true, source };
    const view = VIEWS.find((v) => v.key === segment);
    if (view || !segment.startsWith(OLD_PREFIX)) return { view, moved: false };
    const pluginID = segment.slice(OLD_PREFIX.length);
    return { view: VIEWS.find((v) => uses(v, pluginID)), moved: true };
}

// guidesInstall says whether the install guide stands in for a view whose
// plugins are missing.
export const guidesInstall = (view: HostView, os: string) => !view.explainsMissing || !!view.optionalOn?.includes(os as HostOS);

export const readLive = (view: HostView, os: string) =>
    typeof view.live === "object" ? view.live.includes(os as HostOS) : !!view.live;

export const viewLimits = (view: HostView, os: string) => view.limits?.[os as HostOS];

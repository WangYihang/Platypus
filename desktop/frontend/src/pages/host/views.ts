import { type TextKey, t } from "@/i18n";
import type { HostOS } from "@/lib/hostSystem";
import type { Access, Permission } from "@/lib/permissions";

// The views of one host: what the sidebar, the command palette and the URL
// know about them. plugins/registry.tsx has the component of each.


// layout:viewGroups has their names.
export const VIEW_GROUPS = ["overview", "files", "system", "security", "logs"] as const;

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
    limits?: Partial<Record<HostOS, TextKey>>;
    // A host that only lets itself be looked at refuses what the view asks
    // for (#710): on every OS, or on these.
    lookOnlyRefuses?: true | readonly HostOS[];
}

const sys = (...names: string[]) => names.map((n) => `com.platypus.sys-${n}`);
const onEachOS = (name: string) => ({
    linux: sys(`${name}-linux`),
    darwin: sys(`${name}-darwin`),
    windows: sys(`${name}-windows`),
});

// These run a PowerShell script there, which such a host does not take yet.
const WINDOWS = ["windows"] as const;

const TABLE = [
    { key: "info", group: "overview", plugins: sys("info"), explainsMissing: true },
    { key: "timeline", group: "overview", plugins: [] },
    { key: "usage", group: "overview", plugins: [] },
    { key: "reports", group: "overview", plugins: [] },
    { key: "desktop", group: "overview", plugins: [], needs: "desktops:open", lookOnlyRefuses: true },
    { key: "ssh-tools", group: "overview", plugins: [], needs: "hosts:exec", lookOnlyRefuses: true },

    {
        key: "files",
        group: "files",
        lookOnlyRefuses: true,
        plugins: sys("files-read", "files-write"),
        live: true,
        needs: "files:read",
    },
    {
        key: "processes",
        group: "files",
        lookOnlyRefuses: WINDOWS,
        plugins: {
            linux: sys("procs-linux", "process"),
            darwin: sys("procs-darwin", "process"),
            windows: sys("procs-windows", "process"),
        },
        live: true,
    },

    {
        key: "services",
        group: "system",
        lookOnlyRefuses: WINDOWS,
        plugins: { linux: sys("systemd-linux"), darwin: sys("services-darwin"), windows: sys("services-windows") },
        // On Linux the server stores which services failed.
        live: ["darwin", "windows"],
    },
    { key: "packages", group: "system", plugins: onEachOS("pkg"), live: true, lookOnlyRefuses: WINDOWS },
    {
        key: "package-audit",
        group: "system",
        lookOnlyRefuses: WINDOWS,
        plugins: { linux: sys("pkg-audit-linux"), windows: sys("pkg-audit-windows") },
        explainsMissing: true,
    },
    {
        // On macOS launchd runs them: see Services.
        key: "tasks",
        group: "system",
        lookOnlyRefuses: WINDOWS,
        plugins: { linux: sys("cron-linux"), windows: sys("tasks-windows") },
        live: true,
    },
    { key: "users", group: "system", plugins: onEachOS("users"), live: true, lookOnlyRefuses: WINDOWS },
    { key: "disks", group: "system", plugins: onEachOS("disk"), live: true, lookOnlyRefuses: WINDOWS },
    { key: "disk-space", group: "system", plugins: { linux: [] }, needs: "files:read" },
    {
        key: "backups",
        group: "system",
        plugins: { linux: sys("files-read") },
        // It says so for the checks that need the plugin.
        explainsMissing: true,
    },
    // On Windows these are the drives again: see Disks.
    { key: "mounts", group: "system", plugins: { linux: sys("mounts-linux"), darwin: sys("mounts-darwin") }, live: true, lookOnlyRefuses: ["linux"] },
    {
        key: "containers",
        group: "system",
        plugins: { linux: sys("containers-linux") },
        explainsMissing: true,
    },
    {
        key: "hardware",
        group: "system",
        plugins: { linux: sys("hardware-linux") },
        explainsMissing: true,
    },
    {
        key: "developer-tools",
        group: "system",
        plugins: { linux: sys("devtools-linux") },
        explainsMissing: true,
    },
    {
        key: "repositories",
        group: "system",
        plugins: { linux: sys("git-repos-linux") },
        explainsMissing: true,
    },
    {
        key: "environment",
        group: "system",
        lookOnlyRefuses: true,
        plugins: onEachOS("env"),
        explainsMissing: true,
        optionalOn: ["darwin", "windows"],
        limits: {
            darwin: "layout:viewLimits.environment.darwin",
            windows: "layout:viewLimits.environment.windows",
        },
    },

    {
        key: "security",
        group: "security",
        lookOnlyRefuses: WINDOWS,
        plugins: { linux: sys("security"), darwin: sys("security"), windows: sys("security-windows") },
    },
    {
        key: "vulnerabilities",
        group: "security",
        plugins: { linux: sys("pkg-linux") },
        explainsMissing: true,
    },
    {
        key: "ssh",
        group: "security",
        plugins: { linux: sys("ssh-audit-linux") },
        explainsMissing: true,
    },
    {
        key: "logins",
        group: "security",
        plugins: { linux: sys("logins-linux") },
        explainsMissing: true,
    },
    {
        key: "autostart",
        group: "security",
        plugins: { linux: sys("autostart-linux") },
        explainsMissing: true,
    },
    {
        key: "file-integrity",
        group: "security",
        lookOnlyRefuses: true,
        plugins: { linux: sys("files-read") },
        explainsMissing: true,
    },
    {
        key: "credential-files",
        group: "security",
        plugins: { linux: sys("credential-files-linux") },
        explainsMissing: true,
    },
    {
        key: "network-security",
        group: "security",
        plugins: { linux: sys("net-security-linux") },
        explainsMissing: true,
    },
    { key: "neighbours", group: "security", plugins: { linux: [] } },
    { key: "network", group: "security", plugins: onEachOS("net"), live: true, lookOnlyRefuses: WINDOWS },
    { key: "reachability", group: "security", plugins: [], needs: "hosts:exec", lookOnlyRefuses: true },
    { key: "port-forwarding", group: "security", plugins: [], needs: "tunnels:open", lookOnlyRefuses: true },
    { key: "firewall", group: "security", plugins: onEachOS("firewall"), live: true, lookOnlyRefuses: WINDOWS },
    {
        key: "file-caps",
        group: "security",
        lookOnlyRefuses: true,
        plugins: { linux: sys("file-caps-linux") },
        live: true,
    },
    // The places of the audit are paths of Linux, some of macOS.
    { key: "config", group: "security", plugins: { linux: sys("config-audit"), darwin: sys("config-audit") }, lookOnlyRefuses: true },

    {
        key: "logs",
        group: "logs",
        lookOnlyRefuses: WINDOWS,
        plugins: { linux: sys("journald-linux"), darwin: sys("log-darwin"), windows: sys("log-windows") },
    },
    {
        key: "history",
        group: "logs",
        lookOnlyRefuses: true,
        plugins: onEachOS("command-history"),
        explainsMissing: true,
        optionalOn: ["darwin", "windows"],
        limits: {
            windows: "layout:viewLimits.history.windows",
        },
    },
    { key: "plugins", group: "logs", plugins: [], live: true },
] as const satisfies readonly Omit<HostView, "title">[];

export type HostViewKey = (typeof TABLE)[number]["key"];

export const HOST_VIEWS = TABLE.map((view) => ({
    ...view,
    get title() {
        return t(`layout:views.${view.key}`);
    },
}));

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

/** What the views have to know of a host. */
export interface ViewedHost {
    os?: string;
    look_only: boolean;
}

/** Whether the host refuses what a view asks for. */
export function lookOnlyRefuses(view: HostView, { os, look_only }: ViewedHost): boolean {
    const refuses = view.lookOnlyRefuses;
    return look_only && !!refuses && (refuses === true || refuses.includes(os as HostOS));
}

// hostViews are the views that a host has and the caller may open.
export function hostViews(host: ViewedHost, { can }: Pick<Access, "can">): HostView[] {
    return VIEWS.filter((v) => viewPlugins(v, host.os ?? "") && !lookOnlyRefuses(v, host) && (!v.needs || can(v.needs)));
}

/** The views that only a look-only host with Windows refuses. */
export const notYetOnWindows = () => VIEWS.filter((v) => typeof v.lookOnlyRefuses === "object" && v.lookOnlyRefuses.includes("windows"));

// It only runs and ends programs, so a host that refuses that does not get it.
const [ACTS] = sys("process");

// missingPlugins are the ones a view lacks on this host. Nothing is missing
// while the installed set is unknown (still loading, or not the caller's to
// see).
export function missingPlugins(view: HostView, { os = "", look_only }: ViewedHost, installed: ReadonlySet<string> | null): string[] {
    return installed ? (viewPlugins(view, os) ?? []).filter((id) => !installed.has(id) && !(look_only && id === ACTS)) : [];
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

export function viewLimits(view: HostView, os: string): string | undefined {
    const limits = view.limits?.[os as HostOS];
    return limits && t(limits);
}

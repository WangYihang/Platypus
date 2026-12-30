import { type TextKey, t } from "@/i18n";
import { adminNav } from "@edition/plain";
import type { Access, Permission } from "@/lib/permissions";

// The navigation, once: the tab row, the sub-tabs, the command palette,
// the project switcher and the redirects of old URLs all read it.

export interface NavPage {
    // Below /projects/:slug for project pages, below / for global ones.
    path: string;
    label: string;
    // The page is for who holds one of these; for everyone when unset. The
    // server checks every request; this only decides what to offer.
    needs?: readonly [Permission, ...Permission[]];
    // More words the command palette finds the page by.
    keywords?: string;
    // Shows a number: the hosts that wait for approval, or the open alerts.
    count?: "pending" | "alerts";
    // Another view of the first sub-tab, which has the switch to it: not a
    // sub-tab itself.
    view?: boolean;
    // The page's sub-tabs. The first one is where the page opens.
    children?: readonly NavPage[];
}

export interface Page extends Omit<NavPage, "label" | "children"> {
    label: TextKey;
    children?: readonly Page[];
}

// named gives the pages their names in the current language.
const named = (pages: readonly Page[]): readonly NavPage[] =>
    pages.map(({ label, children, ...page }) => ({
        ...page,
        ...(children && { children: named(children) }),
        get label() {
            return t(label);
        },
    }));

// What starts a task: a report, a command, an upgrade, a plugin, a file, a
// scan or a reading.
export const TASKS = ["hosts:read", "hosts:exec", "hosts:upgrade", "plugins:manage", "files:write", "files:delete", "hosts:scan", "inventory:refresh"] as const satisfies readonly Permission[];

// mayOpen is whether a page is one for the caller.
export const mayOpen = ({ can }: Access, page: NavPage | undefined) => !page?.needs || can(...page.needs);

export const PROJECT_NAV = named([
    { path: "overview", label: "layout:nav.overview", keywords: "dashboard" },
    {
        path: "hosts",
        label: "layout:nav.hosts",
        keywords: "fleet machines agents",
        count: "pending",
        children: [
            { path: "hosts", label: "layout:nav.hosts" },
            { path: "hosts/topology", label: "layout:nav.topology", keywords: "graph network", view: true },
            { path: "hosts/map", label: "layout:nav.map", keywords: "globe world places location geo", view: true },
            {
                path: "hosts/enrollment",
                label: "layout:nav.enrollment",
                keywords: "enroll",
                count: "pending",
                children: [
                    { path: "hosts/enrollment/approvals", label: "layout:nav.approvals", keywords: "pending approve reject", count: "pending" },
                    { path: "hosts/enrollment/install", label: "layout:nav.installCommands", needs: ["hosts:enroll"], keywords: "artifacts curl" },
                    { path: "hosts/enrollment/join-keys", label: "layout:nav.joinKeys", needs: ["hosts:enroll"], keywords: "image clone template" },
                    { path: "hosts/enrollment/tokens", label: "layout:nav.enrollmentTokens", needs: ["hosts:enroll"], keywords: "pat" },
                ],
            },
            { path: "hosts/archived", label: "layout:nav.archived", keywords: "restore" },
        ],
    },
    {
        path: "alerts",
        label: "layout:nav.alerts",
        keywords: "notifications warnings",
        count: "alerts",
        children: [
            { path: "alerts", label: "layout:nav.alerts", count: "alerts" },
            { path: "alerts/rules", label: "layout:nav.rules", keywords: "alert rules" },
            { path: "alerts/channels", label: "layout:nav.channels", needs: ["alerts:manage"], keywords: "slack feishu lark webhook notifications send" },
            { path: "alerts/mutes", label: "layout:nav.mutes", keywords: "mute silence quiet maintenance snooze" },
        ],
    },
    {
        path: "activity",
        label: "layout:nav.activity",
        keywords: "history log",
        children: [
            { path: "activity/sessions", label: "layout:nav.sessions" },
            { path: "activity/events", label: "layout:nav.events", keywords: "audit" },
            { path: "activity/logs", label: "layout:nav.logSearch", needs: ["files:read"], keywords: "search journal container grep syslog" },
            // Whoever may start a task may read what became of it.
            { path: "activity/tasks", label: "layout:nav.tasks", needs: TASKS, keywords: "bulk commands upgrades installs running" },
            { path: "activity/scripts", label: "layout:nav.scripts", needs: ["hosts:exec"], keywords: "saved schedule cron bash python powershell" },
            { path: "activity/recordings", label: "layout:nav.recordings", keywords: "terminal playback" },
            { path: "activity/transfers", label: "layout:nav.transfers", keywords: "uploads downloads" },
        ],
    },
    {
        path: "security",
        label: "layout:nav.security",
        keywords: "findings scan",
        children: [
            { path: "security", label: "layout:nav.findings" },
            { path: "security/inspections", label: "layout:nav.inspections", keywords: "checks baseline compliance audit schedule" },
        ],
    },
    {
        path: "inventory",
        label: "layout:nav.inventory",
        keywords: "environment command history search",
        children: [
            { path: "inventory", label: "layout:nav.search" },
            { path: "inventory/problems", label: "layout:nav.problems", keywords: "health broken failed raid disk memory hardware" },
            { path: "inventory/backups", label: "layout:nav.backups", keywords: "restic borg dump rsync snapshot restore" },
            { path: "inventory/vulnerabilities", label: "layout:nav.vulnerabilities", keywords: "cve packages updates patch" },
            { path: "inventory/compare", label: "layout:nav.compare", keywords: "hosts diff difference drift packages services" },
            { path: "inventory/file-changes", label: "layout:nav.fileChanges", keywords: "integrity tamper modified passwd sudoers" },
            { path: "inventory/machines", label: "layout:nav.networkMachines", keywords: "neighbours arp mac discovery without agent unknown" },
        ],
    },
    {
        path: "settings",
        label: "layout:nav.settings",
        keywords: "project",
        children: [
            { path: "settings/general", label: "layout:nav.general", keywords: "identity slug delete relay gateway through other hosts join key" },
            { path: "settings/members", label: "layout:nav.members", keywords: "team roles users" },
            { path: "settings/collection", label: "layout:nav.dataCollection", needs: ["inventory:policy", "projects:settings"], keywords: "inventory policy log forwarding" },
            { path: "settings/port-forwarding", label: "layout:nav.portForwarding", keywords: "tunnels socks proxy targets" },
            { path: "settings/remote-desktop", label: "layout:nav.remoteDesktop", keywords: "vnc rdp screen clipboard" },
            { path: "settings/ssh-tools", label: "layout:nav.sshTools", keywords: "ssh scp sftp rsync git vscode editor" },
            { path: "settings/displays", label: "layout:nav.displays", needs: ["projects:settings"], keywords: "wall big screen kiosk tv link" },
        ],
    },
]);

// The saved servers, one level above GLOBAL_NAV, which is one server's.
export const SERVERS_HREF = "/servers";

export const GLOBAL_NAV = named([
    { path: "projects", label: "layout:nav.projects" },
    { path: "marketplace", label: "layout:nav.marketplace", keywords: "plugins" },
    {
        path: "admin",
        label: "layout:nav.admin",
        needs: ["admin:users", "admin:roles", "admin:settings"],
        children: [
            { path: "admin/users", label: "layout:nav.users", needs: ["admin:users"] },
            { path: "admin/access-control", label: "layout:nav.accessControl", needs: ["admin:roles"], keywords: "roles permissions" },
            { path: "admin/settings", label: "layout:nav.serverSettings", needs: ["admin:settings"] },
            { path: "admin/channels", label: "layout:nav.serverChannels", needs: ["admin:settings"], keywords: "notifications messages feishu slack telegram email webhook" },
            { path: "admin/activity", label: "layout:nav.activity", needs: ["activity:read"], keywords: "audit login accounts rights" },
            { path: "admin/plugin-publishers", label: "layout:nav.pluginPublishers", needs: ["admin:settings"], keywords: "trust keys" },
            ...adminNav,
            { path: "admin/protections", label: "layout:nav.protections", needs: ["admin:settings"], keywords: "security hardening second factor password defaults" },
            { path: "admin/server", label: "layout:nav.serverStatus", needs: ["admin:settings"], keywords: "metrics memory cpu goroutines uptime version" },
        ],
    },
]);

export const ADMIN_PAGE = GLOBAL_NAV.find((p) => p.path === "admin")!;

// MOVED_PAGES are project pages that used to live elsewhere. What
// followed the old path, and the query, stay.
export const MOVED_PAGES: Readonly<Record<string, string>> = {
    enrollment: "hosts/enrollment",
    members: "settings/members",
};

export function projectHref(slug: string, path = "overview"): string {
    return `/projects/${slug}/${path}`;
}

export const DEFAULT_HOST_VIEW = "info";

export function hostHref(slug: string, hostID: string, view: string = DEFAULT_HOST_VIEW): string {
    return projectHref(slug, `hosts/${hostID}/${view}`);
}

/** The page of a guest in the terminal of somebody else. uninvited is for one that is not shared. */
export function sharedHref(slug: string, id: string, uninvited = false): string {
    return `/projects/${slug}/shared/${id}${uninvited ? "?uninvited=true" : ""}`;
}

// alertsHref is the open alerts, which is where the page opens, or those
// of a kind of rule in any state.
export function alertsHref(slug: string, kind?: string): string {
    return projectHref(slug, kind ? `alerts/list?kind=${kind}` : "alerts");
}

// taskHref is a task, or what one host of it (its seq) answered.
export function taskHref(slug: string, taskID: string, seq?: number): string {
    return projectHref(slug, `activity/tasks/${taskID}${seq === undefined ? "" : `?host=${seq}`}`);
}

const SCRIPTS = "activity/scripts";

export function scriptHref(slug: string, id?: string, page?: "edit"): string {
    return projectHref(slug, [SCRIPTS, id, page].filter(Boolean).join("/"));
}

/** The scripts that come with the server. */
export const readyScriptsHref = (slug: string) => scriptHref(slug, "ready");

/** The form of a new script, filled in from another one. */
export function newScriptHref(slug: string, from?: string): string {
    return scriptHref(slug, `new${from ? `?from=${from}` : ""}`);
}

const INSPECTIONS = "security/inspections";

export function inspectionHref(slug: string, id?: string): string {
    return projectHref(slug, id ? `${INSPECTIONS}/${id}` : INSPECTIONS);
}

// inspectionRunHref is a run with these filters on its results. The
// server links to it from the messages of channels.
export function inspectionRunHref(slug: string, runID: string, query: readonly [string, string][] = []): string {
    const search = new URLSearchParams(query.map((q) => [...q])).toString();
    return projectHref(slug, `${INSPECTIONS}/runs/${runID}${search && `?${search}`}`);
}

// hostsHref is the host list with these filters in its URL, or with the
// enroll dialog open.
export function hostsHref(
    slug: string,
    query: { status?: "online" | "offline"; agent?: "outdated"; machine?: "shared"; sort?: "last_seen"; desc?: "true"; enroll?: "1" } = {},
): string {
    const search = new URLSearchParams(query).toString();
    return projectHref(slug, search ? `hosts?${search}` : "hosts");
}

// compareHref is these hosts side by side.
export function compareHref(slug: string, hostIDs: readonly string[]): string {
    const search = new URLSearchParams(hostIDs.map((id) => ["host", id]));
    return projectHref(slug, `inventory/compare?${search}`);
}

// logSearchHref is the search in the logs, of these hosts.
export function logSearchHref(slug: string, hostIDs: readonly string[] = []): string {
    const search = new URLSearchParams(hostIDs.map((id) => ["host", id]));
    return projectHref(slug, `activity/logs?${search}`);
}

// allPages is a navigation with its sub-tabs, parents first. A sub-tab
// with its parent's path is the parent.
export function allPages(pages: readonly NavPage[]): NavPage[] {
    return pages.flatMap((p) => [p, ...allPages((p.children ?? []).filter((c) => c.path !== p.path))]);
}

const under = (path: string, page: string) => path === page || path.startsWith(`${page}/`);

// activePage is the page of a list that path is on or below. The longest
// one wins: "hosts/archived" is not the "hosts" sub-tab.
export function activePage(pages: readonly NavPage[], path: string): NavPage | undefined {
    return pages.filter((p) => under(path, p.path)).sort((a, b) => b.path.length - a.path.length)[0];
}

// pathInProject is what follows /projects/:slug/ in a location.
export function pathInProject(pathname: string): string {
    return pathname.split("/").slice(3).join("/");
}

// sameSectionHref is where another project opens from pathname: the same
// section, without the host or filters, which are the old project's.
export function sameSectionHref(slug: string, pathname: string): string {
    return projectHref(slug, activePage(allPages(PROJECT_NAV), pathInProject(pathname))?.path);
}

// subTabs are the sub-tabs of a page.
export function subTabs(page: NavPage | undefined): NavPage[] {
    return (page?.children ?? []).filter((c) => !c.view);
}

// isHostID is false for the pages beside /hosts/:hostId.
export function isHostID(segment: string | undefined): segment is string {
    return !!segment && !allPages(PROJECT_NAV).some((p) => p.path === `hosts/${segment}`);
}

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

// What starts a task on many hosts: a command, an upgrade or a plugin.
export const TASKS = ["hosts:exec", "hosts:upgrade", "plugins:manage"] as const satisfies readonly Permission[];

// mayOpen is whether a page is one for the caller.
export const mayOpen = ({ can }: Access, page: NavPage | undefined) => !page?.needs || can(...page.needs);

export const PROJECT_NAV: readonly NavPage[] = [
    { path: "overview", label: "Overview", keywords: "dashboard" },
    {
        path: "hosts",
        label: "Hosts",
        keywords: "fleet machines agents",
        count: "pending",
        children: [
            { path: "hosts", label: "Hosts" },
            { path: "hosts/topology", label: "Topology", keywords: "mesh graph network", view: true },
            { path: "hosts/map", label: "Map", keywords: "globe world places location geo", view: true },
            {
                path: "hosts/enrollment",
                label: "Enrollment",
                keywords: "enroll",
                count: "pending",
                children: [
                    { path: "hosts/enrollment/approvals", label: "Approvals", keywords: "pending approve reject", count: "pending" },
                    { path: "hosts/enrollment/install", label: "Install commands", needs: ["hosts:enroll"], keywords: "artifacts curl" },
                    { path: "hosts/enrollment/tokens", label: "Enrollment tokens", needs: ["hosts:enroll"], keywords: "pat" },
                ],
            },
            { path: "hosts/archived", label: "Archived", keywords: "restore" },
        ],
    },
    {
        path: "alerts",
        label: "Alerts",
        keywords: "notifications warnings",
        count: "alerts",
        children: [
            { path: "alerts", label: "Alerts", count: "alerts" },
            { path: "alerts/rules", label: "Rules", keywords: "alert rules" },
            { path: "alerts/channels", label: "Channels", needs: ["alerts:manage"], keywords: "slack feishu lark notifications send" },
        ],
    },
    {
        path: "activity",
        label: "Activity",
        keywords: "history log",
        children: [
            { path: "activity/sessions", label: "Sessions" },
            { path: "activity/events", label: "Events", keywords: "audit" },
            // Whoever may start a task may read what became of it.
            { path: "activity/tasks", label: "Tasks", needs: TASKS, keywords: "bulk commands upgrades installs running" },
            { path: "activity/recordings", label: "Recordings", keywords: "terminal playback" },
            { path: "activity/transfers", label: "Transfers", keywords: "uploads downloads" },
        ],
    },
    {
        path: "security",
        label: "Security",
        keywords: "findings scan",
        children: [
            { path: "security", label: "Findings" },
            { path: "security/inspections", label: "Inspections", keywords: "checks baseline compliance audit schedule" },
        ],
    },
    {
        path: "inventory",
        label: "Inventory",
        keywords: "environment command history search",
        children: [
            { path: "inventory", label: "Search" },
            { path: "inventory/problems", label: "Problems", keywords: "health broken failed raid disk memory hardware" },
            { path: "inventory/backups", label: "Backups", keywords: "restic borg dump rsync snapshot restore" },
            { path: "inventory/compare", label: "Compare", keywords: "hosts diff difference drift packages services" },
            { path: "inventory/file-changes", label: "File changes", keywords: "integrity tamper modified passwd sudoers" },
            { path: "inventory/machines", label: "Network machines", keywords: "neighbours arp mac discovery without agent unknown" },
        ],
    },
    {
        path: "settings",
        label: "Settings",
        keywords: "project",
        children: [
            { path: "settings/general", label: "General", keywords: "identity slug delete" },
            { path: "settings/members", label: "Members", keywords: "team roles users" },
            { path: "settings/collection", label: "Data collection", needs: ["inventory:policy", "projects:settings"], keywords: "inventory policy log forwarding" },
        ],
    },
];

export const GLOBAL_NAV: readonly NavPage[] = [
    { path: "projects", label: "Projects" },
    { path: "servers", label: "Servers" },
    { path: "marketplace", label: "Marketplace", keywords: "plugins" },
    {
        path: "admin",
        label: "Admin",
        needs: ["admin:users", "admin:roles", "admin:settings"],
        children: [
            { path: "admin/users", label: "Users", needs: ["admin:users"] },
            { path: "admin/access-control", label: "Access control", needs: ["admin:roles"], keywords: "roles permissions" },
            { path: "admin/settings", label: "Server settings", needs: ["admin:settings"] },
            { path: "admin/plugin-publishers", label: "Plugin publishers", needs: ["admin:settings"], keywords: "trust keys" },
            { path: "admin/server", label: "Server status", needs: ["admin:settings"], keywords: "metrics memory cpu goroutines uptime version" },
        ],
    },
];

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

// alertsHref is the open alerts, which is where the page opens, or those
// of a kind of rule in any state.
export function alertsHref(slug: string, kind?: string): string {
    return projectHref(slug, kind ? `alerts/list?kind=${kind}` : "alerts");
}

export function taskHref(slug: string, taskID: string): string {
    return projectHref(slug, `activity/tasks/${taskID}`);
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
    query: { status?: "online" | "offline"; agent?: "outdated"; sort?: "last_seen"; desc?: "true"; enroll?: "1" } = {},
): string {
    const search = new URLSearchParams(query).toString();
    return projectHref(slug, search ? `hosts?${search}` : "hosts");
}

// compareHref is these hosts side by side.
export function compareHref(slug: string, hostIDs: readonly string[]): string {
    const search = new URLSearchParams(hostIDs.map((id) => ["host", id]));
    return projectHref(slug, `inventory/compare?${search}`);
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

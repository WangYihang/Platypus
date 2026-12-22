import { CommandDialog } from "cmdk";
import { Monitor, Plus, Server, Settings2, TerminalSquare } from "lucide-react";
import { useDeferredValue, useMemo, useState } from "react";
import { useNavigate } from "react-router-dom";

import { getSessionUser, switchServer } from "@/lib/auth";
import type { Host } from "@/lib/api";
import { hostName } from "@/lib/hostName";
import { useHostSuggestions } from "@/lib/queries/hosts";
import { type Role, hasRole } from "@/lib/roles";
import { useProjectRole } from "@/lib/useProjectRole";
import { hostViews } from "@/pages/host/views";
import { useTerminals, whyNoTerminal } from "@/terminal/terminals";

import CommandMenu from "./CommandMenu";
import { type Command, rankCommands } from "./commandRank";
import { GLOBAL_NAV, type NavPage, PROJECT_NAV, allPages, hostHref, hostsHref, projectHref, sameSectionHref } from "./nav";
import { useShell } from "./ProjectShell";
import { useActiveServerId, useServerList } from "./server-switcher/hooks";
import { hostCommand } from "./TopBar";
import { useRouteHost } from "./useRouteHost";

interface Props {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    onAddServer: () => void;
    onManageServers: () => void;
}

// CommandPalette reaches every page, host, host view, project and server,
// and runs the actions the caller's role allows.
export default function CommandPalette({ open, onOpenChange, ...props }: Props) {
    return (
        <CommandDialog
            open={open}
            onOpenChange={onOpenChange}
            label="Command palette"
            shouldFilter={false}
            contentClassName="fixed top-[12vh] left-1/2 z-50 w-[min(36rem,calc(100vw-2rem))] -translate-x-1/2 overflow-hidden rounded-lg border border-border-strong bg-popover shadow-2xl"
            overlayClassName="fixed inset-0 z-50 bg-overlay"
        >
            {open && <PaletteContent {...props} close={() => onOpenChange(false)} />}
        </CommandDialog>
    );
}

// Views of this many matching hosts are offered, for "web-01 logs".
const HOSTS_WITH_VIEWS = 5;

function PaletteContent({ close, onAddServer, onManageServers }: Omit<Props, "open" | "onOpenChange"> & { close: () => void }) {
    const navigate = useNavigate();
    const go = (href: string) => () => void navigate(href);
    const { project, projects } = useShell();
    const role = useProjectRole(project?.id);
    const { hostID } = useRouteHost();
    const { openShell } = useTerminals();
    const servers = useServerList();
    const activeServer = useActiveServerId();
    const [typed, setTyped] = useState("");
    const query = useDeferredValue(typed);
    const { hosts, more } = useHostSuggestions(project?.id, typed);

    const commands = useMemo((): Command[] => {
        const slug = project?.slug;
        const at = window.location.pathname;
        const hostCommands = slug ? hosts.map((h) => hostCommand(h, "Hosts", go(hostHref(slug, h.id)))) : [];
        const near = hosts.filter((h) => h.id === hostID || (query && mentions(h, query))).slice(0, HOSTS_WITH_VIEWS);
        return [
            ...(slug ? near.flatMap((h) => hostViewCommands(h, h.id === hostID, (view) => go(hostHref(slug, h.id, view)))) : []),
            ...(slug ? pageCommands(PROJECT_NAV, "Pages", role, (p) => go(projectHref(slug, p.path))) : []),
            ...(slug && hasRole(role, "admin")
                ? [
                      {
                          id: "enroll",
                          group: "Actions",
                          label: "Enroll agent",
                          keywords: "add host install",
                          icon: <Plus className="size-4 text-text-secondary" />,
                          run: go(hostsHref(slug, { enroll: "1" })),
                      },
                  ]
                : []),
            ...hosts
                .filter((h) => !whyNoTerminal(h, role))
                .map((h) => ({
                    id: `terminal-${h.id}`,
                    group: "Actions",
                    label: `Open terminal on ${hostName(h)}`,
                    keywords: "shell",
                    icon: <TerminalSquare className="size-4 text-text-secondary" />,
                    run: () => project && openShell({ projectID: project.id, host: h }),
                })),
            ...hostCommands,
            ...projects
                .filter((p) => p.id !== project?.id)
                .map((p) => ({
                    id: `project-${p.id}`,
                    group: "Projects",
                    label: p.name,
                    hint: "Project",
                    keywords: p.slug,
                    run: go(sameSectionHref(p.slug, at)),
                })),
            ...pageCommands(GLOBAL_NAV, "Server", getSessionUser()?.role, (p) => go(`/${p.path}`)),
            { id: "page-account", group: "Server", label: "Account", keywords: "password tokens", run: go("/account") },
            { id: "page-ai-agents", group: "Server", label: "AI agents", keywords: "mcp connect claude codex cursor token", run: go("/account/ai-agents") },
            { id: "page-preferences", group: "Server", label: "Preferences", keywords: "density terminal font", run: go("/preferences") },
            ...servers
                .filter((s) => s.id !== activeServer)
                .map((s) => ({
                    id: `server-${s.id}`,
                    group: "Server",
                    label: `Switch to ${s.name}`,
                    hint: s.url,
                    icon: <Server className="size-4 text-text-secondary" />,
                    run: () => void switchServer(s.id),
                })),
            {
                id: "server-add",
                group: "Server",
                label: "Add server…",
                icon: <Plus className="size-4 text-text-secondary" />,
                run: onAddServer,
            },
            {
                id: "server-manage",
                group: "Server",
                label: "Manage servers…",
                keywords: "rename remove",
                icon: <Settings2 className="size-4 text-text-secondary" />,
                run: onManageServers,
            },
        ];
        // The callbacks only change with the shell around them.
        // oxlint-disable-next-line react/exhaustive-deps
    }, [project, projects, role, hosts, hostID, servers, activeServer, query]);

    return (
        <CommandMenu
            label="Command palette"
            placeholder={project ? "Go to a page, host or project, or run a command…" : "Go to a page or project…"}
            commands={commands}
            more={more}
            onQuery={setTyped}
            onRun={(c) => {
                close();
                // Once the dialog is gone, so it does not take back the
                // keyboard from what this opens.
                setTimeout(c.run, 0);
            }}
        />
    );
}

function pageCommands(
    nav: readonly NavPage[],
    group: string,
    role: Role | undefined,
    run: (p: NavPage) => () => void,
): Command[] {
    const parent = new Map(allPages(nav).flatMap((p) => (p.children ?? []).map((c) => [c.path, p.label] as const)));
    return allPages(nav)
        .filter((p) => hasRole(role, p.minRole))
        .map((p) => ({
            id: `page-${p.path}`,
            group,
            label: p.label,
            hint: parent.get(p.path),
            keywords: p.keywords,
            run: run(p),
        }));
}

const mentions = (h: Host, query: string) =>
    query.split(/\s+/).some((w) => w && rankCommands([hostCommand(h, "", () => {})], w).length > 0);

function hostViewCommands(h: Host, here: boolean, run: (view: string) => () => void): Command[] {
    const name = hostName(h);
    return hostViews(h.os ?? "").map((v) => ({
        id: `view-${h.id}-${v.key}`,
        group: name,
        // On the host's own page the view alone says enough.
        label: here ? v.title : `${name}: ${v.title}`,
        hint: here ? name : undefined,
        icon: <Monitor className="size-4 text-text-secondary" />,
        run: run(v.key),
    }));
}

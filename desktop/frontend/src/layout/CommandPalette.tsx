import { Monitor, Plus, Server, Settings2, TerminalSquare } from "lucide-react";
import { Dialog } from "radix-ui";
import { useDeferredValue, useMemo, useState } from "react";
import { useLocation, useNavigate } from "react-router-dom";

import { tabCommands } from "@/hosttabs/tabCommands";
import { useTabActions, useWideEnough } from "@/hosttabs/useOpenHosts";
import { switchServer } from "@/lib/auth";
import type { Host } from "@/lib/api";
import { hostName } from "@/lib/hostName";
import { onCloseAutoFocus } from "@/lib/returnFocus";
import { keyLabel } from "@/lib/shortcuts";
import { useHostSuggestions, useHostsOfProjects } from "@/lib/queries/hosts";
import { accessOnHost } from "@/lib/lookOnly";
import type { Access } from "@/lib/permissions";
import { readPreference } from "@/lib/preferences";
import { severalServers } from "@/lib/servers";
import { useAccess } from "@/lib/useAccess";
import { hostViews } from "@/pages/host/views";
import { useTerminals, whyNoTerminal } from "@/terminal/terminals";

import CommandMenu from "./CommandMenu";
import { type Command, rankCommands } from "./commandRank";
import { GLOBAL_NAV, type NavPage, PROJECT_NAV, allPages, hostHref, hostsHref, mayOpen, projectHref, sameSectionHref } from "./nav";
import { useShell } from "./ProjectShell";
import { useActiveServerId, useServerList } from "./server-switcher/hooks";
import { hostCommand } from "./TopBar";
import { useGuideCommands } from "./useGuideCommands";
import { useRouteHost } from "./useRouteHost";
import { language, type T, useT } from "@/i18n";

interface Props {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    onAddServer: () => void;
    onManageServers: () => void;
    onShortcuts: () => void;
}

// CommandPalette reaches every page, host, host view, project and server,
// and runs the actions the caller's role allows. In every language it finds
// them by their English words too.
export default function CommandPalette({ open, onOpenChange, ...props }: Props) {
    const t = useT();
    return (
        <Dialog.Root open={open} onOpenChange={onOpenChange}>
            <Dialog.Portal>
                <Dialog.Overlay className="fixed inset-0 z-50 bg-overlay" />
                <Dialog.Content
                    aria-label={t("layout:palette.title")}
                    aria-describedby={undefined}
                    onCloseAutoFocus={onCloseAutoFocus}
                    className="fixed top-[12vh] left-1/2 z-50 w-[min(36rem,calc(100vw-2rem))] -translate-x-1/2 overflow-hidden rounded-lg border border-border-strong bg-popover shadow-2xl"
                >
                    <Dialog.Title className="sr-only">{t("layout:palette.title")}</Dialog.Title>
                    <PaletteContent {...props} close={() => onOpenChange(false)} />
                </Dialog.Content>
            </Dialog.Portal>
        </Dialog.Root>
    );
}

// Views of this many matching hosts are offered, for "web-01 logs".
const HOSTS_WITH_VIEWS = 5;

function PaletteContent({ close, onAddServer, onManageServers, onShortcuts }: Omit<Props, "open" | "onOpenChange"> & { close: () => void }) {
    const t = useT();
    const navigate = useNavigate();
    const go = (href: string) => () => void navigate(href);
    const { project, projects } = useShell();
    const access = useAccess(project?.id);
    // activity:read in a project is not that of the server.
    const onServer = useAccess();
    const { hostID } = useRouteHost();
    const { openShell } = useTerminals();
    const servers = useServerList();
    const activeServer = useActiveServerId();
    const [typed, setTyped] = useState("");
    const query = useDeferredValue(typed);
    const guides = useGuideCommands(query, go);
    const { hosts, more } = useHostSuggestions(project?.id, typed);
    const elsewhere = useHostsOfProjects(project ? [] : projects, typed);

    const { pathname } = useLocation();
    const tabActions = useTabActions();
    const wide = useWideEnough();

    const commands = useMemo((): Command[] => {
        const slug = project?.slug;
        const server = t("layout:palette.server");
        const hostCommands = slug ? hosts.map((h) => hostCommand(h, t("layout:nav.hosts"), go(hostHref(slug, h.id)))) : [];
        const near = hosts.filter((h) => h.id === hostID || (query && mentions(h, query))).slice(0, HOSTS_WITH_VIEWS);
        const inTabs = tabCommands(t, tabActions, near, wide);
        return [
            ...inTabs.tabs,
            ...inTabs.opens,
            ...(slug ? near.flatMap((h) => hostViewCommands(h, access, h.id === hostID, (view) => go(hostHref(slug, h.id, view)))) : []),
            ...(slug ? pageCommands(t, PROJECT_NAV, t("layout:palette.pages"), access, (p) => go(projectHref(slug, p.path))) : []),
            ...(slug && access.can("hosts:enroll")
                ? [
                      {
                          id: "enroll",
                          group: t("layout:palette.actions"),
                          label: t("layout:palette.enroll"),
                          keywords: "add host install",
                          icon: <Plus className="size-4 text-text-secondary" />,
                          run: go(hostsHref(slug, { enroll: "1" })),
                      },
                  ]
                : []),
            ...hosts
                .filter((h) => !whyNoTerminal(h, access))
                .map((h) => ({
                    id: `terminal-${h.id}`,
                    group: t("layout:palette.actions"),
                    label: t("layout:palette.terminal", { host: hostName(h) }),
                    keywords: "shell",
                    icon: <TerminalSquare className="size-4 text-text-secondary" />,
                    run: () => project && openShell({ projectID: project.id, host: h }),
                })),
            ...inTabs.does,
            ...hostCommands,
            ...elsewhere.flatMap((h) => {
                const of = projects.find((p) => p.id === h.project_id);
                return of ? [hostCommand(h, of.name, go(hostHref(of.slug, h.id)))] : [];
            }),
            ...projects
                .filter((p) => p.id !== project?.id)
                .map((p) => ({
                    id: `project-${p.id}`,
                    group: t("layout:nav.projects"),
                    label: p.name,
                    hint: t("layout:palette.project"),
                    keywords: p.slug,
                    run: go(sameSectionHref(p.slug, pathname)),
                })),
            ...pageCommands(t, GLOBAL_NAV, server, onServer, (p) => go(`/${p.path}`)),
            { id: "page-account", group: server, label: t("layout:user.account"), keywords: "password tokens", run: go("/account") },
            { id: "page-cli", group: server, label: t("layout:user.cli"), keywords: "platypus-cli login terminal code token", run: go("/account/cli") },
            { id: "page-ai-agents", group: server, label: t("layout:user.agents"), keywords: "mcp connect claude codex cursor token", run: go("/account/ai-agents") },
            { id: "page-help", group: server, label: t("layout:user.help"), keywords: "guides documentation docs manual", run: go("/help") },
            { id: "shortcuts", group: server, label: t("layout:user.shortcuts"), hint: readPreference("ui.singleKeys") ? keyLabel("general.overview") : undefined, keywords: "keyboard shortcuts keys hotkeys", run: onShortcuts },
            { id: "page-preferences", group: server, label: t("layout:user.preferences"), keywords: "density terminal font", run: go("/preferences") },
            ...servers
                .filter((s) => s.id !== activeServer)
                .map((s) => ({
                    id: `server-${s.id}`,
                    group: server,
                    label: t("layout:servers.switchTo", { name: s.name }),
                    hint: s.url,
                    icon: <Server className="size-4 text-text-secondary" />,
                    run: () => void switchServer(s.id),
                })),
            ...(severalServers()
                ? [
                      {
                          id: "server-add",
                          group: server,
                          label: t("layout:servers.add"),
                          icon: <Plus className="size-4 text-text-secondary" />,
                          run: onAddServer,
                      },
                  ]
                : []),
            {
                id: "server-manage",
                group: server,
                label: t("layout:servers.manage"),
                keywords: "rename remove",
                icon: <Settings2 className="size-4 text-text-secondary" />,
                run: onManageServers,
            },
        ];
        // The callbacks only change with the shell around them.
        // oxlint-disable-next-line react/exhaustive-deps
    }, [t, project, projects, access, onServer, hosts, elsewhere, hostID, servers, activeServer, query, pathname, wide]);

    return (
        <CommandMenu
            label={t("layout:palette.title")}
            placeholder={project ? t("layout:palette.goInProject") : t("layout:palette.go")}
            commands={commands}
            below={guides}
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
    t: T,
    nav: readonly NavPage[],
    group: string,
    access: Access,
    run: (p: NavPage) => () => void,
): Command[] {
    const parent = new Map(allPages(nav).flatMap((p) => (p.children ?? []).map((c) => [c.path, p.label] as const)));
    return allPages(nav)
        .filter((p) => mayOpen(access, p))
        .map((p) => ({
            id: `page-${p.path}`,
            group,
            label: p.label,
            hint: parent.get(p.path),
            keywords: language() === "en-US" ? p.keywords : `${p.keywords ?? ""} ${p.path}`,
            run: run(p),
        }));
}

const mentions = (h: Host, query: string) =>
    query.split(/\s+/).some((w) => w && rankCommands([hostCommand(h, "", () => {})], w).length > 0);

function hostViewCommands(h: Host, access: Access, here: boolean, run: (view: string) => () => void): Command[] {
    const name = hostName(h);
    return hostViews(h, accessOnHost(access, h)).map((v) => ({
        id: `view-${h.id}-${v.key}`,
        group: name,
        // On the host's own page the view alone says enough.
        label: here ? v.title : `${name}: ${v.title}`,
        hint: here ? name : undefined,
        icon: <Monitor className="size-4 text-text-secondary" />,
        run: run(v.key),
    }));
}

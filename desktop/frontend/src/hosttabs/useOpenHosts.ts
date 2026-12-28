import { useCallback, useContext, useMemo } from "react";
import { UNSAFE_DataRouterContext as DataRouterContext, matchPath, useLocation, useNavigate } from "react-router-dom";

import { useShell } from "@/layout/ProjectShell";
import { useRouteHost } from "@/layout/useRouteHost";
import type { Host } from "@/lib/api";
import { discardFirst, unsavedNow } from "@/components/unsaved";
import { hostName } from "@/lib/hostName";
import { useMediaQuery } from "@/lib/useMediaQuery";

import { type HostTab, neighbour, tabHref, useHostTabs } from "./tabs";

/** Two hosts need this width: 1280 px. */
export const useWideEnough = () => useMediaQuery("(min-width: 1280px)");

export const tabOf = (host: Host): HostTab => ({ id: host.id, projectID: host.project_id, name: hostName(host), path: "info" });

/** The host whose page is open, as a tab of it would be. */
export function useOpenHost(): HostTab | undefined {
    const { project } = useShell();
    const { hostID, view, host } = useRouteHost();
    const { search } = useLocation();
    const known = useHostTabs((s) => s.tabs.find((t) => t.id === hostID)?.name);
    const projectID = project?.id;
    const name = host ? hostName(host) : (known ?? "");
    return useMemo(
        () => (hostID && view && projectID ? { id: hostID, projectID, name, path: view + search } : undefined),
        [hostID, projectID, name, view, search],
    );
}

/** The id of the host in the address at this moment. What is rendered can be a step behind it. */
export function useHostInAddress(): () => string | undefined {
    const router = useContext(DataRouterContext)?.router;
    return useCallback(() => router && matchPath("/projects/:slug/hosts/:id/*", router.state.location.pathname)?.params.id, [router]);
}

/** What can be done with the tabs, wherever it is asked for. */
export function useTabActions() {
    const navigate = useNavigate();
    const { projects } = useShell();
    const open = useOpenHost();
    const inAddress = useHostInAddress();
    const hrefOf = (tab: HostTab) => {
        const slug = projects.find((p) => p.id === tab.projectID)?.slug;
        return slug && tabHref(slug, tab);
    };
    const go = (tab: HostTab | undefined) => {
        const href = tab && hrefOf(tab);
        if (href) void navigate(href);
    };
    const close = (ids: readonly string[]) => discardFirst(unsavedNow().filter((u) => u.host && ids.includes(u.host)), () => {
        const { tabs, pair, close } = useHostTabs.getState();
        const front = inAddress();
        if (front && ids.includes(front)) {
            const left = tabs.filter((t) => !ids.includes(t.id) || t.id === front);
            const other = pair?.includes(front) ? left.find((t) => t.id !== front && pair.includes(t.id)) : undefined;
            go(other ?? neighbour(left, front));
        }
        close(ids);
    });
    return {
        open,
        hrefOf,
        go,
        /** Opens hosts in tabs, and shows the first. The host whose page is open keeps one. */
        openInTabs: (hosts: readonly Host[]) => {
            useHostTabs.getState().add([...(open ? [open] : []), ...hosts.map(tabOf)]);
            const first = hosts[0];
            if (first) go(useHostTabs.getState().tabs.find((t) => t.id === first.id));
        },
        keep: () => open && useHostTabs.getState().add([open]),
        close,
        /** Closes the tab in front. */
        closeFront: () => {
            const front = inAddress();
            if (front) close([front]);
        },
        reopen: () => go(useHostTabs.getState().reopen()),
        /** Goes to the next tab, or by -1 to the one before. */
        step: (by: 1 | -1) => {
            const { tabs } = useHostTabs.getState();
            const front = inAddress();
            const at = tabs.findIndex((t) => t.id === front);
            go(at < 0 ? tabs.at(by === 1 ? 0 : -1) : tabs[(at + by + tabs.length) % tabs.length]);
        },
        beside: (tab: HostTab) => open && useHostTabs.getState().setPair([open.id, tab.id]),
        alone: () => useHostTabs.getState().setPair(null),
    };
}

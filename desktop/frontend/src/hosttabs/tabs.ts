import { create } from "zustand";

import { projectHref } from "@/layout/nav";

/** A host in a tab. */
export interface HostTab {
    /** The id of the host: it has one tab at most. */
    id: string;
    projectID: string;
    name: string;
    /** What the address has after the host: the view and its filters. */
    path: string;
}

interface TabsState {
    /** Whose tabs they are: a user of a server. */
    of: string;
    tabs: readonly HostTab[];
    /** Closed ones, the last one first. */
    closed: readonly HostTab[];
    /** Hosts with work that ends with their page, such as a remote desktop. */
    working: readonly string[];
    begin: (of: string) => void;
    /** Adds tabs at the end, for hosts that have none. */
    add: (tabs: readonly HostTab[]) => void;
    /** A host is open at this path. While there are tabs it gets one. */
    visit: (tab: HostTab) => void;
    close: (ids: readonly string[]) => void;
    /** The host is gone: its tab as well, for good. */
    forget: (id: string) => void;
    /** Takes the tab that was closed last out of the closed ones, and adds it. */
    reopen: () => HostTab | undefined;
    move: (id: string, to: number) => void;
    /** Drops what is of projects that the user is no longer in. */
    keepProjects: (ids: readonly string[]) => void;
    setWorking: (id: string, on: boolean) => void;
}

const KEY = "platypus.hostTabs";
const MAX_CLOSED = 10;

type Kept = Pick<TabsState, "tabs">;

export const tabHref = (slug: string, { id, path }: Pick<HostTab, "id" | "path">) => projectHref(slug, `hosts/${id}/${path}`);

/** The tab beside a closed one that is shown next. */
export function neighbour(tabs: readonly HostTab[], id: string): HostTab | undefined {
    const at = tabs.findIndex((t) => t.id === id);
    return tabs[at + 1] ?? tabs[at - 1];
}

/** The open hosts, for as long as the window is there: sessionStorage survives a
 *  reload, and each window has its own. */
export const useHostTabs = create<TabsState>((set, get) => ({
    of: "",
    tabs: [],
    closed: [],
    working: [],
    begin: (of) => {
        if (get().of !== of) set({ of, ...read(of), closed: [] });
    },
    add: (more) =>
        set(({ tabs, closed }) => ({
            tabs: [...tabs, ...more.filter((m, i) => more.findIndex((o) => o.id === m.id) === i && !tabs.some((t) => t.id === m.id))],
            closed: closed.filter((c) => !more.some((m) => m.id === c.id)),
        })),
    visit: (tab) => {
        const { tabs, add } = get();
        if (tabs.length === 0) return;
        if (!tabs.some((t) => t.id === tab.id)) return add([tab]);
        const next = tabs.map((t) => (t.id === tab.id && !same(t, tab) ? tab : t));
        if (next.some((t, i) => t !== tabs[i])) set({ tabs: next });
    },
    close: (ids) =>
        set(({ tabs, closed }) => {
            const left = tabs.filter((t) => !ids.includes(t.id));
            const gone = tabs.filter((t) => ids.includes(t.id)).reverse();
            return { tabs: left, closed: [...gone, ...closed].slice(0, MAX_CLOSED) };
        }),
    forget: (id) => {
        get().close([id]);
        set(({ closed }) => ({ closed: closed.filter((c) => c.id !== id) }));
    },
    reopen: () => {
        const last = get().closed[0];
        if (last) get().add([last]);
        return last;
    },
    move: (id, to) =>
        set(({ tabs }) => {
            const tab = tabs.find((t) => t.id === id);
            if (!tab || to < 0 || to >= tabs.length) return {};
            const rest = tabs.filter((t) => t !== tab);
            return { tabs: [...rest.slice(0, to), tab, ...rest.slice(to)] };
        }),
    keepProjects: (ids) =>
        set(({ tabs, closed }) => {
            const mine = (t: HostTab) => ids.includes(t.projectID);
            if (tabs.every(mine) && closed.every(mine)) return {};
            return { tabs: tabs.filter(mine), closed: closed.filter(mine) };
        }),
    setWorking: (id, on) => set(({ working }) => ({ working: on ? [...working, id] : working.filter((w) => w !== id) })),
}));

useHostTabs.subscribe(({ of, tabs }, before) => {
    if (of && tabs !== before.tabs) write(of, { tabs });
});

const same = (a: HostTab, b: HostTab) => a.path === b.path && a.name === b.name && a.projectID === b.projectID;

function stored(): Record<string, Kept> {
    try {
        return JSON.parse(sessionStorage.getItem(KEY) ?? "{}") as Record<string, Kept>;
    } catch {
        return {};
    }
}

function read(of: string): Kept {
    const kept = stored()[of];
    const tabs = Array.isArray(kept?.tabs) ? kept.tabs.filter((t) => t.id && t.projectID && typeof t.path === "string") : [];
    return { tabs };
}

function write(of: string, kept: Kept) {
    try {
        const { [of]: _, ...others } = stored();
        sessionStorage.setItem(KEY, JSON.stringify(kept.tabs.length > 0 ? { ...others, [of]: kept } : others));
    } catch {
        // Private mode: until the page is loaded again.
    }
}

import { useEffect, useMemo, useState } from "react";
import { useLocation, useNavigate } from "react-router-dom";

import { useShell } from "@/layout/ProjectShell";
import { getSession } from "@/lib/auth";
import { cn } from "@/lib/cn";

import HostPage from "./HostPage";
import PairSeam, { usePairWidth } from "./PairSeam";
import { PairContext } from "./pair";
import { type HostTab, tabHref, useHostTabs } from "./tabs";
import { useShellOfTab } from "./useShellOfTab";
import { useHostInAddress, useOpenHost, useWideEnough } from "./useOpenHosts";

/** So many pages stay, those shown last. The heaviest take 20 MB. An older tab reads its page again. */
const MAX_LOADED = 10;

// HostPages has the pages of the hosts, instead of the routes: the open one,
// the one beside it, and those of the tabs that were shown since the page was
// loaded. They stay as they were left, but do nothing while they are hidden.
export default function HostPages() {
    const { projects, loading } = useShell();
    const navigate = useNavigate();
    const at = useLocation();
    const open = useOpenHost();
    const { tabs, pair, working, begin, visit, keepProjects } = useHostTabs();
    const wide = useWideEnough();
    const session = getSession();
    const of = session ? `${session.serverId} ${session.user.id}` : "";

    useEffect(() => begin(of), [begin, of]);
    useEffect(() => {
        if (!loading && projects.length > 0) keepProjects(projects.map((p) => p.id));
    }, [loading, projects, keepProjects]);
    // What is open is known by the address; the tabs only take note of it. By now it
    // can be closed again, and another one be next.
    const inAddress = useHostInAddress();
    useEffect(() => {
        if (open && open.id === inAddress()) visit(open);
    }, [open, inAddress, visit]);
    useShellOfTab(tabs.find((t) => t.id === open?.id)?.id);

    const both: readonly string[] | null = open && wide && pair?.includes(open.id) ? pair : null;
    const pages = useLoaded(open, both);
    const shown = both ?? (open ? [open.id] : []);
    const [width, setWidth] = usePairWidth();
    const common = usePairValues(both?.join());
    const tabOf = (id: string) => (id === open?.id ? open : tabs.find((t) => t.id === id));

    return (
        <div data-testid="host-pages" className={cn("relative flex min-h-0 flex-1", !open && "hidden")}>
            <PairContext value={both && common}>
                {pages.map((id) => {
                    const tab: HostTab | undefined = tabOf(id);
                    const project = projects.find((p) => p.id === tab?.projectID);
                    if (!tab || !project) return null;
                    const href = tabHref(project.slug, tab);
                    const front = id === open?.id;
                    return (
                        <HostPage
                            key={id}
                            id={id}
                            name={tab.name}
                            project={project}
                            href={href}
                            at={front ? at : undefined}
                            shown={shown.includes(id)}
                            front={front}
                            working={working.includes(id)}
                            side={both && (id === both[0] ? "left" : id === both[1] ? "right" : null)}
                            width={width}
                            // The address follows what is used, without a step of its own back.
                            onUse={front || !shown.includes(id) ? undefined : () => void navigate(href, { replace: true })}
                        />
                    );
                })}
            </PairContext>
            {both && <PairSeam width={width} setWidth={setWidth} />}
        </div>
    );
}

/** The hosts whose pages are there, in the order of the document. */
function useLoaded(open: HostTab | undefined, both: readonly string[] | null): readonly string[] {
    const { tabs, working } = useHostTabs();
    const shown = both ?? (open ? [open.id] : []);
    const [seen, setSeen] = useState<readonly string[]>(shown);
    const there = [...seen.filter((id) => !shown.includes(id)), ...shown]
        .filter((id) => id === open?.id || tabs.some((t) => t.id === id))
        .filter((id, i, all) => i >= all.length - MAX_LOADED || working.includes(id));
    if (there.join() !== seen.join()) setSeen(there);
    // Always in the same order: what is moved in the document forgets how far it was scrolled.
    // Only of two side by side the left one has to be first.
    const pages = there.toSorted();
    return both ? [...both, ...pages.filter((id) => !both.includes(id))] : pages;
}

// What the two of a pair have in common, for as long as they are one.
function usePairValues(of: string | undefined) {
    const [{ pair, values }, setCommon] = useState<{ pair?: string; values: Record<string, unknown> }>({ values: {} });
    const now = pair === of ? values : undefined;
    return useMemo(
        () => ({
            values: now ?? {},
            set: (name: string, next: (before: unknown) => unknown) =>
                setCommon((c) => {
                    const before = c.pair === of ? c.values : {};
                    return { pair: of, values: { ...before, [name]: next(before[name]) } };
                }),
        }),
        [now, of],
    );
}

import { useEffect, useState } from "react";
import { useLocation } from "react-router-dom";

import { useShell } from "@/layout/ProjectShell";
import { getSession } from "@/lib/auth";
import { cn } from "@/lib/cn";

import HostPage from "./HostPage";
import { type HostTab, tabHref, useHostTabs } from "./tabs";
import { useShellOfTab } from "./useShellOfTab";
import { useHostInAddress, useOpenHost } from "./useOpenHosts";

/** So many pages stay, those shown last. The heaviest take 20 MB. An older tab reads its page again. */
const MAX_LOADED = 10;

// HostPages has the pages of the hosts, instead of the routes: the open one
// and those of the tabs that were shown since the page was loaded. They stay as they were left, but do nothing while they are hidden.
export default function HostPages() {
    const { projects, loading } = useShell();
    const at = useLocation();
    const open = useOpenHost();
    const { tabs, working, begin, visit, keepProjects } = useHostTabs();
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

    const pages = useLoaded(open);
    const tabOf = (id: string) => (id === open?.id ? open : tabs.find((t) => t.id === id));

    return (
        <div data-testid="host-pages" className={cn("flex min-h-0 flex-1", !open && "hidden")}>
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
                        project={project}
                        href={href}
                        at={front ? at : undefined}
                        front={front}
                        working={working.includes(id)}
                    />
                );
            })}
        </div>
    );
}

/** The hosts whose pages are there, in the order of the document. */
function useLoaded(open: HostTab | undefined): readonly string[] {
    const { tabs, working } = useHostTabs();
    const shown = open ? [open.id] : [];
    const [seen, setSeen] = useState<readonly string[]>(shown);
    const there = [...seen.filter((id) => !shown.includes(id)), ...shown]
        .filter((id) => id === open?.id || tabs.some((t) => t.id === id))
        .filter((id, i, all) => i >= all.length - MAX_LOADED || working.includes(id));
    if (there.join() !== seen.join()) setSeen(there);
    // Always in the same order: what is moved in the document forgets how far it was scrolled.
    return there.toSorted();
}

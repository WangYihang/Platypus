import { Activity, Suspense, memo, useMemo } from "react";
import { IsRestoringProvider } from "@tanstack/react-query";
import { type Location, NavigationType, Route, Routes, UNSAFE_LocationContext as LocationContext, UNSAFE_RouteContext as RouteContext, parsePath } from "react-router-dom";

import StateView from "@/components/StateView";
import { lazyPart } from "@/components/lazyPart";
import { ShellOfProject } from "@/layout/ProjectShell";
import type { Project } from "@/lib/api";
import { cn } from "@/lib/cn";
import { FRONT_ATTRIBUTE, FrontProvider } from "@/lib/front";

import { loadHostPage } from "./hostPage";
import { useKeptData } from "./useKeptData";
import { SIDEBAR_WIDTH } from "./PairSeam";
import { PageOfHost } from "./useKeepWorking";

const HostViewRoute = lazyPart(loadHostPage);

// Without the routes around it, what changes the filters of a page begins at
// the address of that page, and not at the one in the browser.
const NO_ROUTES = { outlet: null, matches: [], isDataRoute: false };

interface Props {
    id: string;
    name: string;
    project: Project;
    href: string;
    /** The address in the browser, if it is that of this page. */
    at?: Location;
    shown: boolean;
    /** The keys and the address are for it. */
    front: boolean;
    /** It has work that must go on while it is hidden. */
    working: boolean;
    side: "left" | "right" | null;
    /** How much of the width the left one has, in percent. */
    width: number;
    /** It is on the screen, but not in front, and gets used. */
    onUse?: () => void;
}

/** The page of one host, at an address of its own. What happens in other tabs does not render it again. */
export default memo(function HostPage({ id, name, project, href, at, shown, front, working, side, width, onUse }: Props) {
    const place = useMemo(() => {
        const own = { pathname: "/", search: "", hash: "", state: null, key: "", ...parsePath(href) } as Location;
        return { location: at ?? own, navigationType: NavigationType.Pop };
    }, [at, href]);
    useKeptData(project.id, id, !shown);
    return (
        // Hidden, it has no effects: nothing is asked for, and no connection is open.
        <Activity mode={shown || working ? "visible" : "hidden"}>
            <div
                hidden={!shown}
                {...{ [FRONT_ATTRIBUTE]: front }}
                data-testid="host-page"
                role={side ? "region" : undefined}
                aria-label={side ? name : undefined}
                onPointerDownCapture={onUse}
                onFocusCapture={onUse}
                className={cn("flex min-h-0 min-w-0 flex-1", !shown && "hidden")}
                style={side ? { flex: side === "left" ? `${width} 1 ${SIDEBAR_WIDTH}px` : `${100 - width} 1 0px` } : undefined}
            >
                <IsRestoringProvider value={!shown}>
                    <ShellOfProject project={project}>
                        <FrontProvider value={front}>
                            <PageOfHost value={id}>
                                <LocationContext value={place}>
                                    <RouteContext value={NO_ROUTES}>
                                        <Suspense fallback={<StateView state="loading" />}>
                                            <Routes>
                                                <Route path="/projects/:projectSlug/hosts/:hostId/:view" element={<HostViewRoute bare={side === "right"} />} />
                                            </Routes>
                                        </Suspense>
                                    </RouteContext>
                                </LocationContext>
                            </PageOfHost>
                        </FrontProvider>
                    </ShellOfProject>
                </IsRestoringProvider>
            </div>
        </Activity>
    );
});

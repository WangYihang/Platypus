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
import { PageOfHost } from "./useKeepWorking";

const HostViewRoute = lazyPart(loadHostPage);

// Without the routes around it, what changes the filters of a page begins at
// the address of that page, and not at the one in the browser.
const NO_ROUTES = { outlet: null, matches: [], isDataRoute: false };

interface Props {
    id: string;
    project: Project;
    href: string;
    /** The address in the browser, if it is that of this page. */
    at?: Location;
    /** It is the one on the screen. */
    front: boolean;
    /** It has work that must go on while it is hidden. */
    working: boolean;
}

/** The page of one host, at an address of its own. What happens in other tabs does not render it again. */
export default memo(function HostPage({ id, project, href, at, front, working }: Props) {
    const place = useMemo(() => {
        const own = { pathname: "/", search: "", hash: "", state: null, key: "", ...parsePath(href) } as Location;
        return { location: at ?? own, navigationType: NavigationType.Pop };
    }, [at, href]);
    useKeptData(project.id, id, !front);
    return (
        // Hidden, it has no effects: nothing is asked for, and no connection is open.
        <Activity mode={front || working ? "visible" : "hidden"}>
            <div
                hidden={!front}
                {...{ [FRONT_ATTRIBUTE]: front }}
                data-testid="host-page"
                className={cn("flex min-h-0 min-w-0 flex-1", !front && "hidden")}
            >
                <IsRestoringProvider value={!front}>
                    <ShellOfProject project={project}>
                        <FrontProvider value={front}>
                            <PageOfHost value={id}>
                                <LocationContext value={place}>
                                    <RouteContext value={NO_ROUTES}>
                                        <Suspense fallback={<StateView state="loading" />}>
                                            <Routes>
                                                <Route path="/projects/:projectSlug/hosts/:hostId/:view" element={<HostViewRoute />} />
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

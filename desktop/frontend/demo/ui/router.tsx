import { type RouteObject, createHashRouter } from "react-router-dom";

import { HOME } from "./addresses";
import DemoFrame from "./DemoFrame";
import { MISSING_PAGES } from "./missing";
import NotInDemo from "./NotInDemo";
import SignedOut from "./SignedOut";

const SIGN_IN = new Set(["/login", "/onboarding"]);

const join = (above: string, path = "") => (path.startsWith("/") ? path : path ? `${above}/${path}` : above);

function onlyDemo(routes: RouteObject[], above = ""): RouteObject[] {
    return routes.map((route) => {
        const path = join(above, route.path);
        // Shells with pages below them stay in any case: their tabs lead back.
        if (route.children) return { ...route, children: onlyDemo(route.children, path) } as RouteObject;
        if (SIGN_IN.has(path)) return { path, element: <SignedOut /> };
        return MISSING_PAGES.has(path) ? { ...route, handle: undefined, element: <NotInDemo /> } : route;
    });
}

/** Takes the place of src/platform/router.ts: the address is behind the #, so any folder will do. */
export function createRouter(routes: RouteObject[]) {
    if (/^#?(\/(login|onboarding)?)?$/.test(location.hash)) history.replaceState(null, "", `#${HOME}`);
    return createHashRouter([{ element: <DemoFrame />, children: onlyDemo(routes) }]);
}

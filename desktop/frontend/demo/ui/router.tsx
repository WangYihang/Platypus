import { type RouteObject, createHashRouter } from "react-router-dom";

import { HOME } from "./addresses";
import DemoFrame from "./DemoFrame";
import SignedOut from "./SignedOut";

const SIGN_IN = new Set(["/login", "/onboarding"]);

/** Nobody signs in to the demo. */
const withoutSignIn = (routes: RouteObject[]): RouteObject[] =>
    routes.map((route) => {
        if (SIGN_IN.has(route.path ?? "")) return { path: route.path, element: <SignedOut /> };
        return route.children ? ({ ...route, children: withoutSignIn(route.children) } as RouteObject) : route;
    });

/** Takes the place of src/platform/router.ts: the address is behind the #, so any folder will do. */
export function createRouter(routes: RouteObject[]) {
    if (/^#?(\/(login|onboarding)?)?$/.test(location.hash)) history.replaceState(null, "", `#${HOME}`);
    return createHashRouter([{ element: <DemoFrame />, children: withoutSignIn(routes) }]);
}

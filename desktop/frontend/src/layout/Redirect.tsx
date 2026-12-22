import { useContext, useEffect } from "react";
import {
    type Location,
    UNSAFE_DataRouterContext as RouterContext,
    createPath,
    useLocation,
    useNavigate,
    useParams,
} from "react-router-dom";

// Goto is <Navigate replace>, but only while its address is still the
// open one. Navigate acts from an effect, which can come after the user has
// clicked on something else (a page's code or a slow render is between the
// two), and then takes them back.
export function Goto({ to }: { to: string }) {
    const { key } = useLocation();
    const router = useContext(RouterContext)?.router;
    const navigate = useNavigate();
    useEffect(() => {
        if (!router || router.state.location.key === key) void navigate(to, { replace: true });
    }, [router, key, navigate, to]);
    return null;
}

// Redirect sends an address to where the page is now, and keeps the query
// and the hash. `to` is absolute; ":projectSlug" and other parameters are
// filled in from the route, and what a "*" matched is added at the end.
// `query` stands in for a query the address does not have.
export default function Redirect({ to, query = "" }: { to: string; query?: string }) {
    const { search, hash } = useLocation();
    const { "*": rest, ...params } = useParams();
    const path = to.replace(/:(\w+)/g, (_, name: string) => params[name] ?? "");
    return <Goto to={createPath({ pathname: rest ? `${path}/${rest}` : path, search: search || query, hash })} />;
}

// returnTo is the page someone was sent to log in from, in full.
export function returnTo(state: unknown): string {
    const from = (state as { from?: Partial<Location> } | null)?.from;
    return from?.pathname ? `${from.pathname}${from.search ?? ""}${from.hash ?? ""}` : "/projects";
}

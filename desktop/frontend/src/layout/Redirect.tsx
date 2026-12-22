import { type Location, Navigate, useLocation, useParams } from "react-router-dom";

// Redirect sends an address to where the page is now, and keeps the query
// and the hash. `to` is absolute; ":projectSlug" and other parameters are
// filled in from the route, and what a "*" matched is added at the end.
// `query` stands in for a query the address does not have.
export default function Redirect({ to, query = "" }: { to: string; query?: string }) {
    const { search, hash } = useLocation();
    const { "*": rest, ...params } = useParams();
    const path = to.replace(/:(\w+)/g, (_, name: string) => params[name] ?? "");
    return <Navigate replace to={{ pathname: rest ? `${path}/${rest}` : path, search: search || query, hash }} />;
}

// returnTo is the page someone was sent to log in from, in full.
export function returnTo(state: unknown): string {
    const from = (state as { from?: Partial<Location> } | null)?.from;
    return from?.pathname ? `${from.pathname}${from.search ?? ""}${from.hash ?? ""}` : "/projects";
}

import { useMatch } from "react-router-dom";

import type { Host } from "@/lib/api";
import { useProjectHosts } from "@/lib/queries/hosts";

import { isHostID } from "./nav";
import { useShell } from "./ProjectShell";

// The header and the terminal dock sit above the routes with these
// parameters, where useParams may not see them, so both hooks match the
// whole location.

export function useProjectSlug(): string | undefined {
    return useMatch("/projects/:projectSlug/*")?.params.projectSlug;
}

// useRouteHost is the host whose page is open: its id, the view, and its
// row in the host list once that has loaded.
export function useRouteHost(): { hostID?: string; view?: string; host?: Host } {
    const { project } = useShell();
    const match = useMatch("/projects/:projectSlug/hosts/:hostId/:view?");
    const hostID = isHostID(match?.params.hostId) ? match?.params.hostId : undefined;
    const hosts = useProjectHosts(project?.id, { enabled: !!hostID });
    if (!hostID) return {};
    return { hostID, view: match?.params.view, host: hosts.data?.find((h) => h.id === hostID) };
}

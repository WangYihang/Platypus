import { useMemo } from "react";
import { useQueries } from "@tanstack/react-query";

import { translated } from "@/i18n";
import { type AccessLevels, getAccess, getAccessLevels, getRoleDocument, listMyPermissions, listProjects, type Project } from "@/lib/api";
import { getSessionUser } from "@/lib/auth";
import { qk } from "@/lib/queryKeys";

import type { AccessDocument } from "./document";
import { allPermissions } from "./levels";

export interface AccessData {
    levels: AccessLevels;
    all: string[];
    /** What the caller can give: to a role what their own role on the
     *  server has, to a token what they hold anywhere. */
    held: ReadonlySet<string>;
    describe: (permission: string) => string;
    projects: Project[];
    projectNames: ReadonlyMap<string, string>;
}

/** What the form needs to know of the server and the caller. */
export function useAccessData(kind: AccessDocument["kind"]) {
    const user = getSessionUser();
    const [levels, access, mine, projects] = useQueries({
        queries: [
            { queryKey: qk.accessLevels(), queryFn: getAccessLevels },
            { queryKey: qk.access(user?.id, undefined), queryFn: () => getAccess() },
            {
                queryKey: [...qk.access(user?.id, undefined), "toGive", kind],
                queryFn: () => (kind === "token" ? listMyPermissions() : permissionsOfRole(user?.role ?? "")),
            },
            { queryKey: qk.projects(), queryFn: listProjects, enabled: kind === "token" },
        ],
    });
    const data = useMemo((): AccessData | undefined => {
        if (!levels.data || !access.data || !mine.data || (kind === "token" && !projects.data)) return undefined;
        const descriptions = new Map(access.data.permissions.map((p) => [p.slug, p.description]));
        const all = allPermissions(levels.data);
        const list = projects.data ?? [];
        return {
            levels: levels.data,
            all,
            held: new Set(mine.data === "all" ? all : mine.data),
            describe: (p) => translated("common:permissions", p, descriptions.get(p) ?? p).replace(/[.。]$/, ""),
            projects: list,
            projectNames: new Map(list.map((p) => [p.slug, nameWithSlug(p)])),
        };
    }, [kind, levels.data, access.data, mine.data, projects.data]);
    const failed = [levels, access, mine, projects].find((q) => q.error);
    return { data, error: failed?.error, retry: () => failed?.refetch() };
}

/** Two projects can have one name, so the slug is there unless it says the
 *  same. */
const nameWithSlug = ({ name, slug }: Project) => (name.toLowerCase() === slug ? name : `${name} (${slug})`);

// An admin can give every permission, whatever the role's list says.
const permissionsOfRole = async (slug: string) =>
    slug === "admin" ? "all" : (await getRoleDocument(slug)).value.permissions;

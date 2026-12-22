import { Link, useLocation } from "react-router-dom";

import CountBadge from "@/components/CountBadge";
import { segmentItem, segmentList } from "@/components/ui/tabs";
import { getSessionUser } from "@/lib/auth";
import { usePendingHostCount } from "@/lib/queries/hosts";
import { hasRole } from "@/lib/roles";
import { useProjectRole } from "@/lib/useProjectRole";

import { GLOBAL_NAV, type NavPage, PROJECT_NAV, activePage, allPages, pathInProject, projectHref, subTabs } from "./nav";
import { useShell } from "./ProjectShell";
import { useProjectSlug } from "./useRouteHost";

export const pendingLabel = (n: number) => `${n} host${n === 1 ? "" : "s"} waiting for approval`;

// useNavScope is what a navigation needs to know about where it is: the
// project, the caller's role there (or on the server, outside a project)
// and the path the nav entries are compared with.
export function useNavScope() {
    const { pathname } = useLocation();
    const projectSlug = useProjectSlug();
    const { project } = useShell();
    const projectRole = useProjectRole(project?.id);
    const pending = usePendingHostCount(project?.id);
    if (!projectSlug) {
        return {
            pages: GLOBAL_NAV,
            path: pathname.slice(1),
            role: getSessionUser()?.role,
            pending: 0,
            href: (p: NavPage) => `/${p.path}`,
        };
    }
    return {
        pages: PROJECT_NAV,
        path: pathInProject(pathname),
        role: projectRole,
        pending,
        href: (p: NavPage) => projectHref(projectSlug, p.path),
    };
}

// SubNav is the switch between the sub-tabs of a page.
export default function SubNav({ of }: { of: string }) {
    const { pages, path, role, pending, href } = useNavScope();
    const page = allPages(pages).find((p) => p.path === of);
    const tabs = subTabs(page).filter((t) => hasRole(role, t.minRole));
    const active = activePage(tabs, path);
    return (
        <nav aria-label={`${page?.label} pages`} className={segmentList}>
            {tabs.map((t) => (
                <Link key={t.path} to={href(t)} aria-current={t === active ? "page" : undefined} className={segmentItem}>
                    {t.label}
                    {t.pending && <CountBadge count={pending} label={pendingLabel(pending)} />}
                </Link>
            ))}
        </nav>
    );
}

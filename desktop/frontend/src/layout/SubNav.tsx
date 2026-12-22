import { Link, useLocation } from "react-router-dom";

import CountBadge from "@/components/CountBadge";
import { segmentItem, segmentList } from "@/components/ui/tabs";
import { getSessionUser } from "@/lib/auth";
import { alertsTone, useAlertsSummary } from "@/lib/queries/alerts";
import { usePendingHostCount } from "@/lib/queries/hosts";
import { hasRole } from "@/lib/roles";
import { useProjectRole } from "@/lib/useProjectRole";

import { GLOBAL_NAV, type NavPage, PROJECT_NAV, activePage, allPages, pathInProject, projectHref, subTabs } from "./nav";
import { useShell } from "./ProjectShell";
import { useProjectSlug } from "./useRouteHost";

// NavCount is the number beside a tab that has one.
export function NavCount({ of }: { of: NavPage["count"] }) {
    const { project } = useShell();
    const pending = usePendingHostCount(of === "pending" ? project?.id : undefined);
    const { data: alerts } = useAlertsSummary(of === "alerts" ? project?.id : undefined);
    if (of === "pending") {
        return <CountBadge count={pending} label={`${pending} host${pending === 1 ? "" : "s"} waiting for approval`} />;
    }
    if (of !== "alerts" || !alerts) return null;
    return (
        <CountBadge
            count={alerts.open}
            label={`${alerts.open} open alert${alerts.open === 1 ? "" : "s"}`}
            tone={alertsTone(alerts)}
        />
    );
}

// useNavScope is what a navigation needs to know about where it is: the
// project, the caller's role there (or on the server, outside a project)
// and the path the nav entries are compared with.
export function useNavScope() {
    const { pathname } = useLocation();
    const projectSlug = useProjectSlug();
    const { project } = useShell();
    const projectRole = useProjectRole(project?.id);
    if (!projectSlug) {
        return {
            pages: GLOBAL_NAV,
            path: pathname.slice(1),
            role: getSessionUser()?.role,
            href: (p: NavPage) => `/${p.path}`,
        };
    }
    return {
        pages: PROJECT_NAV,
        path: pathInProject(pathname),
        role: projectRole,
        href: (p: NavPage) => projectHref(projectSlug, p.path),
    };
}

// SubNav is the switch between the sub-tabs of a page.
export default function SubNav({ of }: { of: string }) {
    const { pages, path, role, href } = useNavScope();
    const page = allPages(pages).find((p) => p.path === of);
    const tabs = subTabs(page).filter((t) => hasRole(role, t.minRole));
    const active = activePage(tabs, path);
    return (
        <nav aria-label={`${page?.label} pages`} className={segmentList}>
            {tabs.map((t) => (
                <Link key={t.path} to={href(t)} aria-current={t === active ? "page" : undefined} className={segmentItem}>
                    {t.label}
                    <NavCount of={t.count} />
                </Link>
            ))}
        </nav>
    );
}

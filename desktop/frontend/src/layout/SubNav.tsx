import { Link, useLocation } from "react-router-dom";

import CountBadge from "@/components/CountBadge";
import { segmentItem, segmentList } from "@/components/ui/tabs";
import { alertsTone, useAlertsSummary } from "@/lib/queries/alerts";
import { usePendingHostCount } from "@/lib/queries/hosts";
import { useShownTab } from "@/lib/shownTab";
import { useAccess } from "@/lib/useAccess";

import { GLOBAL_NAV, type NavPage, PROJECT_NAV, activePage, allPages, mayOpen, pathInProject, projectHref, subTabs } from "./nav";
import { useShell } from "./ProjectShell";
import { useProjectSlug } from "./useRouteHost";
import { useT } from "@/i18n";

// NavCount is the number beside a tab that has one.
export function NavCount({ of }: { of: NavPage["count"] }) {
    const t = useT();
    const { project } = useShell();
    const pending = usePendingHostCount(of === "pending" ? project?.id : undefined);
    const { data: alerts } = useAlertsSummary(of === "alerts" ? project?.id : undefined);
    if (of === "pending") {
        return <CountBadge count={pending} label={t("layout:pendingHosts", { count: pending })} />;
    }
    if (of !== "alerts" || !alerts) return null;
    return (
        <CountBadge
            count={alerts.open}
            label={t("layout:openAlerts", { count: alerts.open })}
            tone={alertsTone(alerts.by_severity)}
        />
    );
}

// useNavScope is what a navigation needs to know about where it is: the
// project, what the caller may do there (or on the server, outside a
// project) and the path the nav entries are compared with.
export function useNavScope() {
    const { pathname } = useLocation();
    const projectSlug = useProjectSlug();
    const { project } = useShell();
    const access = useAccess(projectSlug ? project?.id : undefined);
    if (!projectSlug) {
        return {
            pages: GLOBAL_NAV,
            path: pathname.slice(1),
            access,
            href: (p: NavPage) => `/${p.path}`,
        };
    }
    return {
        pages: PROJECT_NAV,
        path: pathInProject(pathname),
        access,
        href: (p: NavPage) => projectHref(projectSlug, p.path),
    };
}

// SubNav is the switch between the sub-tabs of a page.
export default function SubNav({ of }: { of: string }) {
    const t = useT();
    const { pages, path, access, href } = useNavScope();
    const page = allPages(pages).find((p) => p.path === of);
    const tabs = subTabs(page).filter((t) => mayOpen(access, t));
    const active = activePage(tabs, path);
    const row = useShownTab<HTMLElement>(active?.path);
    return (
        <nav ref={row} aria-label={page && t("layout:pagesOf", { page: page.label })} className={segmentList}>
            {tabs.map((tab) => (
                <Link key={tab.path} to={href(tab)} aria-current={tab === active ? "page" : undefined} className={segmentItem}>
                    {tab.label}
                    <NavCount of={tab.count} />
                </Link>
            ))}
        </nav>
    );
}

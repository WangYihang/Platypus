import { Link, Outlet, useLocation } from "react-router-dom";

import EnrollmentWaitBanner from "@/components/EnrollmentWaitBanner";
import PageShell from "@/components/PageShell";
import { Badge } from "@/components/ui/badge";
import { useCurrentProject } from "@/layout/ProjectShell";
import { hostsHref, projectHref } from "@/layout/nav";
import SubNav from "@/layout/SubNav";
import { useRouteHost } from "@/layout/useRouteHost";
import type { HostFilterValues } from "@/lib/api";
import { counted } from "@/lib/nouns";
import { DECIDED, useHostFilters, useHostSummary } from "@/lib/queries/hosts";
import { useAccess } from "@/lib/useAccess";

import EnrollAgentButton from "./fleet/enroll/EnrollAgentButton";
import EnrollAgentWizard from "./fleet/enroll/EnrollAgentWizard";
import { useT } from "@/i18n";

const decided = (f: HostFilterValues) => f.status.filter((s) => DECIDED.includes(s.value)).reduce((n, s) => n + s.count, 0);

// HostsShell is the frame of /hosts/*: the heading with the sub-tabs, the
// enroll wizard (opened by ?enroll=1) and the banner that waits for an
// agent. One host is a page of its own, with its own heading: see HostPages.
export default function HostsShell() {
    const t = useT();
    const project = useCurrentProject();
    const { can } = useAccess(project.id);
    const { hostID } = useRouteHost();
    const { data: counts } = useHostSummary(project.id);
    const { data: filters } = useHostFilters(project.id);
    // The list says how to get a first host, with the same button.
    const { pathname } = useLocation();
    const onList = pathname.replace(/\/$/, "") === projectHref(project.slug, "hosts");
    const first = onList && filters?.status.length === 0;

    const enrolling = (
        <>
            <EnrollmentWaitBanner projectID={project.id} projectSlug={project.slug} />
            <EnrollAgentWizard />
        </>
    );
    if (hostID) return <>{enrolling}<Outlet /></>;

    return (
        <PageShell
            title={t("layout:nav.hosts")}
            tabs={<SubNav of="hosts" />}
            actions={
                !first && can("hosts:enroll") && <EnrollAgentButton />
            }
            status={
                counts && !first && (
                    <>
                        <Badge tone={counts.online > 0 ? "success" : "neutral"} dot>
                            {t("hosts:online", { n: counts.online })}
                        </Badge>
                        {counts.waiting > 0 && (
                            <Badge tone="info" dot>
                                {t("hosts:waiting", { n: counts.waiting })}
                            </Badge>
                        )}
                        {counts.offline > 0 && <Badge dot>{t("hosts:offline", { n: counts.offline })}</Badge>}
                        {!!filters?.shared_machine && (
                            <Link
                                className="text-sm text-text-secondary underline underline-offset-2 hover:text-text-primary"
                                to={hostsHref(project.slug, { machine: "shared" })}
                                title={t("hosts:machines.hint")}
                            >
                                {t("hosts:machines.count", {
                                    hosts: counted(t, "host", decided(filters), decided(filters)),
                                    machines: counted(t, "machine", filters.machines, filters.machines),
                                })}
                            </Link>
                        )}
                    </>
                )
            }
            flush
        >
            {enrolling}
            <div className="flex min-h-0 flex-1 flex-col">
                <Outlet />
            </div>
        </PageShell>
    );
}

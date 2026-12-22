import { useQuery } from "@tanstack/react-query";
import { Outlet, useLocation } from "react-router-dom";

import EnrollmentWaitBanner from "@/components/EnrollmentWaitBanner";
import PageShell from "@/components/PageShell";
import { Badge } from "@/components/ui/badge";
import { useCurrentProject } from "@/layout/ProjectShell";
import { projectHref } from "@/layout/nav";
import SubNav from "@/layout/SubNav";
import { useRouteHost } from "@/layout/useRouteHost";
import { getHostSummary } from "@/lib/api";
import { useHostFilters } from "@/lib/queries/hosts";
import { qk } from "@/lib/queryKeys";
import { hasRole } from "@/lib/roles";
import { useProjectRole } from "@/lib/useProjectRole";

import EnrollAgentButton from "./fleet/enroll/EnrollAgentButton";
import EnrollAgentWizard from "./fleet/enroll/EnrollAgentWizard";

// HostsShell is the frame of /hosts/*: the heading with the sub-tabs, the
// enroll wizard (opened by ?enroll=1) and the banner that waits for an
// agent. One host is a page of its own, with its own heading.
export default function HostsShell() {
    const project = useCurrentProject();
    const role = useProjectRole(project.id);
    const { hostID } = useRouteHost();
    const { data: counts } = useQuery({
        queryKey: qk.hostSummary(project.id),
        queryFn: () => getHostSummary(project.id),
    });
    const { data: filters } = useHostFilters(project.id);
    // The list says how to get a first host, with the same button.
    const { pathname } = useLocation();
    const onList = pathname.replace(/\/$/, "") === projectHref(project.slug, "hosts");
    const first = onList && filters?.status.length === 0;

    const body = (
        <>
            <EnrollmentWaitBanner projectID={project.id} projectSlug={project.slug} />
            <EnrollAgentWizard />
            <div className="flex min-h-0 flex-1 flex-col">
                <Outlet />
            </div>
        </>
    );
    if (hostID) return <div className="flex h-full flex-col">{body}</div>;

    return (
        <PageShell
            title="Hosts"
            tabs={<SubNav of="hosts" />}
            actions={
                !first && hasRole(role, "admin") && <EnrollAgentButton />
            }
            status={
                counts && !first && (
                    <>
                        <Badge tone={counts.online > 0 ? "success" : "neutral"} dot>
                            {counts.online} online
                        </Badge>
                        {counts.offline > 0 && <Badge dot>{counts.offline} offline</Badge>}
                    </>
                )
            }
            flush
        >
            {body}
        </PageShell>
    );
}

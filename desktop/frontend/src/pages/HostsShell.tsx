import { CloudDownload } from "lucide-react";
import { useMemo } from "react";
import { Link, Outlet } from "react-router-dom";

import EnrollmentWaitBanner from "@/components/EnrollmentWaitBanner";
import PageShell from "@/components/PageShell";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useCurrentProject } from "@/layout/ProjectShell";
import SubNav from "@/layout/SubNav";
import { useRouteHost } from "@/layout/useRouteHost";
import { useProjectHosts } from "@/lib/queries/hosts";
import { hasRole } from "@/lib/roles";
import { hostCounts } from "@/lib/time";
import { useProjectRole } from "@/lib/useProjectRole";

import EnrollAgentWizard from "./fleet/enroll/EnrollAgentWizard";

// HostsShell is the frame of /hosts/*: the heading with the sub-tabs, the
// enroll wizard (opened by ?enroll=1) and the banner that waits for an
// agent. One host is a page of its own, with its own heading.
export default function HostsShell() {
    const project = useCurrentProject();
    const role = useProjectRole(project.id);
    const { hostID } = useRouteHost();
    const { data: hosts } = useProjectHosts(project.id);
    const counts = useMemo(() => hostCounts(hosts ?? []), [hosts]);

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
                hasRole(role, "admin") && (
                    <Button asChild size="sm">
                        <Link to="?enroll=1" data-testid="hosts-enroll-trigger">
                            <CloudDownload />
                            Enroll agent
                        </Link>
                    </Button>
                )
            }
            status={
                hosts && (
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

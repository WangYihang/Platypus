import {
    Link,
    Outlet,
    useLocation,
    useNavigate,
    useParams,
} from "react-router-dom";
import { ShieldAlert } from "lucide-react";
import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";

import EnrollmentWaitBanner from "../components/EnrollmentWaitBanner";
import PageShell from "../components/PageShell";
import { useCurrentProject } from "../layout/ProjectShell";
import { icons } from "../lib/icons";
import { pendingApprovalCount } from "../lib/api";
import { HOST_SUBVIEWS } from "../lib/hostRoutes";
import { qk } from "../lib/queryKeys";
import { useProjectHosts } from "../lib/queries/hosts";
import { hostCounts } from "../lib/time";
import { belowAdmin, useProjectRole } from "@/lib/useProjectRole";
import { Button } from "@/components/ui/button";

import EnrollAgentWizard from "./fleet/enroll/EnrollAgentWizard";
import { Badge } from "@/components/ui/badge";
import ViewTabs from "@/components/ViewTabs";

// HostsShell is the parent route for /projects/:slug/hosts/*. Owns
// the page title (Hosts), online/offline pills, Enroll button, and
// the View toggle (List ↔ Topology). The host-detail master view
// lives under /hosts/:id/:tab and renders inside the same shell so
// the chrome stays in place when jumping between hosts.
//
// The bottom terminal drawer is NOT owned here. Shells are host-scoped
// and the drawer does hide itself off /hosts, but that is a visibility
// concern it handles internally; mounting it here also unmounted it on
// every navigation away, closing the WebSocket behind each open shell.
// It now sits in ShellChrome via terminal/TerminalDock.
// "list" is /hosts itself; the rest come from the shared sub-view list
// so this switcher and useRouteHostId cannot disagree about what is a
// view and what is a host id.
const VIEWS = ["list", ...HOST_SUBVIEWS] as const;
type HostsView = (typeof VIEWS)[number];

const VIEW_LABELS: Record<HostsView, string> = {
    list: "List",
    topology: "Topology",
    archived: "Archived",
};

export default function HostsShell() {
    const project = useCurrentProject();
    const role = useProjectRole(project.id);
    const navigate = useNavigate();
    const { pathname } = useLocation();
    const { hostId } = useParams<{ hostId?: string }>();

    // Pick the active view from the URL. /hosts → list, /hosts/<view>
    // → that view, /hosts/:hostId/* → list (so the rail stays grouped
    // with the list-mode chrome). A :hostId lands here too and falls
    // through to "list" because it is not one of VIEWS.
    const segments = pathname.split("/").filter(Boolean);
    const hostsIdx = segments.indexOf("hosts");
    const after = hostsIdx >= 0 ? segments[hostsIdx + 1] : undefined;
    const activeView: HostsView =
        after && (VIEWS as readonly string[]).includes(after) && after !== "list"
            ? (after as HostsView)
            : "list";

    const { data: hosts } = useProjectHosts(project.id);

    // Pending approvals badge polls every 10s. The badge surfaces in
    // the header so the operator sees pending approvals from anywhere
    // under /hosts; clicking jumps to /enrollment/approvals.
    const { data: pendingCount = 0 } = useQuery({
        queryKey: qk.pendingHostsCount(project.id),
        queryFn: () => pendingApprovalCount(project.id),
        refetchInterval: 10_000,
    });

    const counts = useMemo(() => hostCounts(hosts ?? []), [hosts]);

    const EnrollIcon = icons.enrollment;
    const actions = (
        <>
            {pendingCount > 0 && (
                <Button asChild variant="outline" size="sm" data-testid="hosts-pending-approvals">
                    <Link
                        to={`/projects/${project.slug}/enrollment/approvals`}
                        title="Hosts awaiting admin approval — agents can't open links until approved"
                    >
                        <ShieldAlert className="size-3.5" />
                        {pendingCount} pending
                    </Link>
                </Button>
            )}
            {!belowAdmin(role) && (
                <Button asChild variant="outline" size="sm">
                    <Link to="?enroll=1" data-testid="hosts-enroll-trigger">
                        <EnrollIcon className="size-3.5" />
                        Enroll agent
                    </Link>
                </Button>
            )}
        </>
    );

    const tabs = (
        <ViewTabs
            data-testid="hosts-subtabs"
            value={activeView}
            onChange={(v) =>
                navigate(
                    v === "list"
                        ? `/projects/${project.slug}/hosts`
                        : `/projects/${project.slug}/hosts/${v}`,
                )
            }
            options={VIEWS.map((v) => ({ value: v, label: VIEW_LABELS[v] }))}
        />
    );

    const body = (
        <>
            <EnrollmentWaitBanner projectID={project.id} projectSlug={project.slug} />
            {/* Mounted at the parent so the wizard floats over any
                sub-view. Open / closed state is driven by the
                `?enroll=1` URL param via useEnrollWizardOpen. */}
            <EnrollAgentWizard />
            <div className="flex min-h-0 flex-1 flex-col">
                <Outlet />
            </div>
        </>
    );

    // One host is a page of its own, with its own heading.
    if (hostId) return <div className="flex h-full flex-col">{body}</div>;

    return (
        <PageShell
            title="Hosts"
            actions={actions}
            tabs={tabs}
            status={
                hosts && (
                    <>
                        <Badge tone={counts.online > 0 ? "success" : "neutral"} dot>
                            {counts.online} online
                        </Badge>
                        {counts.offline > 0 && (
                            <Badge dot>{counts.offline} offline</Badge>
                        )}
                    </>
)
            }
            flush
        >
            {body}
        </PageShell>
    );
}

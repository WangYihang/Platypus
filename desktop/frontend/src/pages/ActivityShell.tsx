import { Outlet } from "react-router-dom";

import PageShell from "@/components/PageShell";
import { useCurrentProject } from "@/layout/ProjectShell";
import SubNav from "@/layout/SubNav";

// ActivityShell is what happened on every host of the project: sessions,
// audit events, recordings and transfers, one sub-tab each.
export default function ActivityShell() {
    const project = useCurrentProject();
    return (
        <PageShell
            title="Activity"
            subtitle={`What's happening across ${project.name}`}
            tabs={<SubNav of="activity" />}
            flush
        >
            <Outlet />
        </PageShell>
    );
}

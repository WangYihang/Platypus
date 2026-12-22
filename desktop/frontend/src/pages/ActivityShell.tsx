import { useParams } from "react-router-dom";

import PageShell from "@/components/PageShell";
import GatedOutlet from "@/layout/GatedOutlet";
import { useCurrentProject } from "@/layout/ProjectShell";
import SubNav from "@/layout/SubNav";

// ActivityShell is what happened on every host of the project: sessions,
// audit events, bulk tasks, recordings and transfers, one sub-tab each. A
// task is a page of its own, with its own heading.
export default function ActivityShell() {
    const project = useCurrentProject();
    const { taskId } = useParams();
    if (taskId) return <GatedOutlet />;
    return (
        <PageShell
            title="Activity"
            subtitle={`What's happening across ${project.name}`}
            tabs={<SubNav of="activity" />}
            flush
        >
            <GatedOutlet />
        </PageShell>
    );
}

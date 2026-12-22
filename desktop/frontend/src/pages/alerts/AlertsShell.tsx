import PageShell from "@/components/PageShell";
import GatedOutlet from "@/layout/GatedOutlet";
import { useCurrentProject } from "@/layout/ProjectShell";
import SubNav from "@/layout/SubNav";

// AlertsShell is what happened on the project's hosts and needs a look,
// and the rules that decide what does.
export default function AlertsShell() {
    const project = useCurrentProject();
    return (
        <PageShell title="Alerts" subtitle={`What changed on the hosts of ${project.name}`} tabs={<SubNav of="alerts" />} flush>
            <GatedOutlet />
        </PageShell>
    );
}

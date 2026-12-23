import PageShell from "@/components/PageShell";
import GatedOutlet from "@/layout/GatedOutlet";
import { useCurrentProject } from "@/layout/ProjectShell";
import SubNav from "@/layout/SubNav";
import { useT } from "@/i18n";

// AlertsShell is what happened on the project's hosts and needs a look,
// and the rules that decide what does.
export default function AlertsShell() {
    const t = useT();
    const project = useCurrentProject();
    return (
        <PageShell title={t("layout:nav.alerts")} subtitle={t("alerts:subtitle", { project: project.name })} tabs={<SubNav of="alerts" />} flush>
            <GatedOutlet />
        </PageShell>
    );
}

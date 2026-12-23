import { useT } from "@/i18n";
import { useParams } from "react-router-dom";

import PageShell from "@/components/PageShell";
import GatedOutlet from "@/layout/GatedOutlet";
import { useCurrentProject } from "@/layout/ProjectShell";
import SubNav from "@/layout/SubNav";
import { useLiveInspections } from "@/lib/queries/inspections";

// SecurityShell is what is wrong on the project's hosts now, and the
// inspections that keep a record of it. An inspection and a run are pages
// of their own, with their own heading.
export default function SecurityShell() {
    const t = useT();
    const { inspectionId, runId } = useParams();
    useLiveInspections(useCurrentProject().id);
    if (inspectionId || runId) return <GatedOutlet />;
    return (
        <PageShell title={t("security:page.title")} subtitle={t("security:page.subtitle")} tabs={<SubNav of="security" />} flush>
            <GatedOutlet />
        </PageShell>
    );
}

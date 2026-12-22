import { useTranslation } from "react-i18next";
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
    const { t } = useTranslation("security");
    const { inspectionId, runId } = useParams();
    useLiveInspections(useCurrentProject().id);
    if (inspectionId || runId) return <GatedOutlet />;
    return (
        <PageShell title={t("page.title")} subtitle={t("page.subtitle")} tabs={<SubNav of="security" />} flush>
            <GatedOutlet />
        </PageShell>
    );
}

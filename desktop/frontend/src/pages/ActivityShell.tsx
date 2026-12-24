import { useLocation, useParams } from "react-router-dom";

import PageShell from "@/components/PageShell";
import GatedOutlet from "@/layout/GatedOutlet";
import { useCurrentProject } from "@/layout/ProjectShell";
import { newScriptHref } from "@/layout/nav";
import SubNav from "@/layout/SubNav";
import { useT } from "@/i18n";

// ActivityShell is what happened on every host of the project: sessions,
// audit events, bulk tasks, scripts, recordings and transfers, one sub-tab each.
// A task or script is a page of its own, with its own heading.
export default function ActivityShell() {
    const t = useT();
    const project = useCurrentProject();
    const { taskId, scriptId } = useParams();
    const { pathname } = useLocation();
    if (taskId || scriptId || pathname === newScriptHref(project.slug)) return <GatedOutlet />;
    return (
        <PageShell
            title={t("layout:nav.activity")}
            subtitle={t("activities:subtitle", { project: project.name })}
            tabs={<SubNav of="activity" />}
            flush
        >
            <GatedOutlet />
        </PageShell>
    );
}

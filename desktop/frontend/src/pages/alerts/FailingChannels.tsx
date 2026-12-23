import { Link } from "react-router-dom";

import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useCurrentProject } from "@/layout/ProjectShell";
import { projectHref } from "@/layout/nav";
import { useAlertsSummary } from "@/lib/queries/alerts";
import { useAccess } from "@/lib/useAccess";
import { useT } from "@/i18n";

// FailingChannels warns over the alerts that somebody who waits for a
// message about them gets none.
export default function FailingChannels() {
    const t = useT();
    const project = useCurrentProject();
    const mayManage = useAccess(project.id).can("alerts:manage");
    const failing = useAlertsSummary(project.id).data?.failing_channels ?? 0;
    if (failing === 0) return null;
    return (
        <Alert
            tone="danger"
            title={t("alerts:failing.title", { count: failing })}
            action={
                mayManage && (
                    <Button asChild size="sm" variant="outline">
                        <Link to={projectHref(project.slug, "alerts/channels")}>{t("alerts:failing.open")}</Link>
                    </Button>
                )
            }
        >
            {t("alerts:failing.stillHere")}
        </Alert>
    );
}

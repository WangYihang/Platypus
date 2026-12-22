import { Link } from "react-router-dom";

import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useCurrentProject } from "@/layout/ProjectShell";
import { projectHref } from "@/layout/nav";
import { useAlertsSummary } from "@/lib/queries/alerts";
import { hasRole } from "@/lib/roles";
import { useProjectRole } from "@/lib/useProjectRole";
import { plural } from "@/pages/fleet/agentUpgrades";

// FailingWebhooks warns over the alerts that somebody who waits for a
// message about them gets none.
export default function FailingWebhooks() {
    const project = useCurrentProject();
    const admin = hasRole(useProjectRole(project.id), "admin");
    const failing = useAlertsSummary(project.id).data?.failing_webhooks ?? 0;
    if (failing === 0) return null;
    return (
        <Alert
            tone="danger"
            title={`Messages to ${plural(failing, "webhook")} do not arrive`}
            action={
                admin && (
                    <Button asChild size="sm" variant="outline">
                        <Link to={projectHref(project.slug, "alerts/webhooks")}>Open webhooks</Link>
                    </Button>
                )
            }
        >
            Every alert is still listed here.
        </Alert>
    );
}

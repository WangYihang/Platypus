import { Badge } from "@/components/ui/badge";
import type { InspectionRun } from "@/lib/api";

import { totals } from "./inspections";
import { useT } from "@/i18n";

/** RunSummary is how a run ended, in a few words. What is not known is
 *  always said: it is not the same as passed. */
export default function RunSummary({ run }: { run: InspectionRun }) {
    const t = useT();
    if (run.state === "running") {
        return (
            <Badge tone="info" dot>
                {t("inspections:run.running", { count: run.hosts })}
            </Badge>
        );
    }
    const { failed, warning, unknown, newly_failed, fixed } = totals(run);
    return (
        <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
            {run.state === "failed" && <Badge tone="warning">{t("inspections:run.givenUp")}</Badge>}
            {run.hosts === 0 && <Badge>{t("inspections:run.noHosts")}</Badge>}
            {failed > 0 && (
                <Badge tone="danger">
                    {/* The number of hosts would count checks the caller may not see. */}
                    {run.hosts_failed === undefined
                        ? t("inspections:run.checksFailed", { count: failed })
                        : t("inspections:run.hostsFailed", { failed: run.hosts_failed, count: run.hosts })}
                </Badge>
            )}
            {failed + warning + unknown === 0 && run.hosts > 0 && run.state === "finished" && <Badge tone="success">{t("inspections:run.allPassed")}</Badge>}
            {warning > 0 && (
                <Badge tone="warning" dot>
                    {t("inspections:run.warnings", { count: warning })}
                </Badge>
            )}
            {unknown > 0 && <Badge dot>{t("inspections:run.unknown", { n: unknown })}</Badge>}
            {newly_failed > 0 && <span className="text-xs text-text-secondary">{t("inspections:run.newlyFailed", { n: newly_failed })}</span>}
            {fixed > 0 && <span className="text-xs text-text-secondary">{t("inspections:run.fixed", { n: fixed })}</span>}
        </span>
    );
}

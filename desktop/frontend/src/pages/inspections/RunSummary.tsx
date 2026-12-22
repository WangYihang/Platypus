import { Badge } from "@/components/ui/badge";
import type { InspectionRun } from "@/lib/api";
import { plural } from "@/pages/fleet/agentUpgrades";

import { totals } from "./inspections";

/** RunSummary is how a run ended, in a few words. What is not known is
 *  always said: it is not the same as passed. */
export default function RunSummary({ run }: { run: InspectionRun }) {
    if (run.state === "running") {
        return (
            <Badge tone="info" dot>
                Running, {plural(run.hosts, "host")} so far
            </Badge>
        );
    }
    const { failed, warning, unknown, newly_failed, fixed } = totals(run);
    return (
        <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
            {run.state === "failed" && <Badge tone="warning">Given up</Badge>}
            {run.hosts === 0 && <Badge>No hosts</Badge>}
            {failed > 0 && (
                <Badge tone="danger">
                    {/* The number of hosts would count checks the caller may not see. */}
                    {run.hosts_failed === undefined ? `${plural(failed, "check")} failed` : `${run.hosts_failed} of ${plural(run.hosts, "host")} failed`}
                </Badge>
            )}
            {failed + warning + unknown === 0 && run.hosts > 0 && run.state === "finished" && <Badge tone="success">All passed</Badge>}
            {warning > 0 && (
                <Badge tone="warning" dot>
                    {plural(warning, "warning")}
                </Badge>
            )}
            {unknown > 0 && <Badge dot>{unknown} unknown</Badge>}
            {newly_failed > 0 && <span className="text-xs text-text-secondary">{newly_failed} newly failed</span>}
            {fixed > 0 && <span className="text-xs text-text-secondary">{fixed} fixed</span>}
        </span>
    );
}

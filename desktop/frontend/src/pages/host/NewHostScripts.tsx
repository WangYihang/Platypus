import { Link } from "react-router-dom";

import RelativeTime from "@/components/RelativeTime";
import Section from "@/components/Section";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import { useCurrentProject } from "@/layout/ProjectShell";
import { taskHref } from "@/layout/nav";
import type { Host } from "@/lib/api";
import type { Access } from "@/lib/permissions";
import { useNewHostRuns } from "@/lib/queries/scripts";
import { HOST_OUTCOMES, outcomeLabel } from "@/pages/tasks/tasks";

// NewHostScripts is how the scripts ended that ran because the host was new
// (#649). Nothing when there was none.
export default function NewHostScripts({ host, access }: { host: Host; access: Access }) {
    const t = useT();
    const { slug } = useCurrentProject();
    const { data: runs } = useNewHostRuns(host.project_id, host.id, access.can("hosts:exec"));
    if (!runs?.length) return null;
    return (
        <Section title={t("scripts:newHosts.title")}>
            <ul className="divide-y rounded-lg border" data-testid="new-host-scripts">
                {runs.map((r) => (
                    <li key={r.script_id} className="flex items-start gap-3 px-4 py-2.5">
                        <Badge tone={HOST_OUTCOMES[r.state].tone}>{outcomeLabel(r.state)}</Badge>
                        <div className="min-w-0 grow wrap-anywhere">
                            <Button asChild variant="link" className="h-auto p-0 whitespace-normal">
                                <Link to={taskHref(slug, r.task_id, r.seq)}>{r.script_name}</Link>
                            </Button>
                            {r.waiting && <p className="text-sm text-text-secondary">{t("scripts:newHosts.waiting")}</p>}
                        </div>
                        <span className="shrink-0 text-sm text-text-secondary">
                            <RelativeTime value={new Date(r.finished_at_ms || r.started_at_ms)} />
                        </span>
                    </li>
                ))}
            </ul>
        </Section>
    );
}

import { Alert } from "@/components/ui/alert";
import { useCurrentProject } from "@/layout/ProjectShell";
import type { Host } from "@/lib/api";
import { useRunningMutes } from "@/lib/queries/alerts";
import { useAccess } from "@/lib/useAccess";
import { useT } from "@/i18n";

import MuteActions from "./MuteActions";
import { MUTED_LOOK, ShowMutes } from "./MutedNow";
import { at, because, ruleOf } from "./words";

// HostMuted says on the page of a host that its alerts are muted. A mute that is for other
// hosts too is changed in the list, where that can be seen.
export default function HostMuted({ host }: { host: Host }) {
    const t = useT();
    const project = useCurrentProject();
    const mayMute = useAccess(project.id).can("alerts:ack");
    const { data } = useRunningMutes(project.id, host.id);
    if (!data?.mutes.length) return null;
    return (
        <div className="grid gap-2">
            {data.mutes.map((m) => {
                const time = at(m.ends_at_ms);
                return (
                    <Alert
                        key={m.id}
                        {...MUTED_LOOK}
                        data-testid="host-muted"
                        title={m.rule_id ? t("alerts:mute.hostRuleLine", { rule: ruleOf(m), time }) : t("alerts:mute.hostLine", { time })}
                        action={m.host_id && mayMute ? <MuteActions mute={m} /> : <ShowMutes slug={project.slug} />}
                    >
                        {because(t, m)}
                    </Alert>
                );
            })}
        </div>
    );
}

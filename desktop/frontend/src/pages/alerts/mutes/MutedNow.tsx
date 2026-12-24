import { BellOff } from "lucide-react";
import { Link } from "react-router-dom";

import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useCurrentProject } from "@/layout/ProjectShell";
import { projectHref } from "@/layout/nav";
import { muteState } from "@/lib/mutes";
import { useRunningMutes } from "@/lib/queries/alerts";
import { useT } from "@/i18n";

import { at, because, hostsOf, ruleOf } from "./words";

export const MUTED_LOOK = { tone: "warning", icon: <BellOff className="text-warning" />, role: "status" } as const;

/** Says on an alert that nobody gets a message about it now. */
export function MutedBadge({ until }: { until?: number }) {
    const t = useT();
    if (!until || muteState({ starts_at_ms: 0, ends_at_ms: until }) === "over") return null;
    return (
        <Badge tone="neutral" title={t("alerts:mute.untilHint", { time: at(until) })}>
            <BellOff aria-hidden />
            {t("alerts:mute.until", { time: at(until) })}
        </Badge>
    );
}

// MutedNow warns over the alerts that messages are held back, so that a
// mute is not forgotten.
export function MutedNow() {
    const t = useT();
    const project = useCurrentProject();
    const { data } = useRunningMutes(project.id);
    const last = data?.mutes[0];
    if (!last) return null;
    const others = data.mutes.length - 1;
    return (
        <Alert
            {...MUTED_LOOK}
            data-testid="muted-now"
            title={t("alerts:mute.line", { hosts: hostsOf(last), rule: ruleOf(last), time: at(last.ends_at_ms) })}
            action={<ShowMutes slug={project.slug} />}
        >
            {because(t, last)}
            {others > 0 && ` · ${t("alerts:mute.others", { count: others })}`}
        </Alert>
    );
}

export function ShowMutes({ slug }: { slug: string }) {
    const t = useT();
    return (
        <Button asChild size="sm" variant="outline">
            <Link to={projectHref(slug, "alerts/mutes")}>{t("alerts:mute.show")}</Link>
        </Button>
    );
}

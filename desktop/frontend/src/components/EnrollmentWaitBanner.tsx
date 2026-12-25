import { Clock, X } from "lucide-react";
import { Link, useSearchParams } from "react-router-dom";

import { Button } from "@/components/ui/button";
import StateSign from "@/components/StateSign";
import { Alert } from "@/components/ui/alert";
import { hostHref } from "@/layout/nav";
import { hostName } from "@/lib/hostName";
import { useArrivals } from "@/pages/fleet/enroll/useArrivals";
import { useT } from "@/i18n";

// EnrollmentWaitBanner tells with `?await=enroll` whether the agent of a new install command
// has shown up, for who closed the wizard before.

interface Props {
    projectID: string;
    projectSlug: string;
}

export default function EnrollmentWaitBanner({ projectID, projectSlug }: Props) {
    const t = useT();
    const [params, setParams] = useSearchParams();
    const active = params.get("await") === "enroll";

    const state = useArrivals(projectID, active);

    if (!active || !state) return null;

    function dismiss() {
        const next = new URLSearchParams(params);
        next.delete("await");
        setParams(next, { replace: true });
    }

    if (state.kind === "arrived") {
        const { first, count } = state;
        const label = hostName(first);
        return (
            <Frame
                tone="success"
                title={
                    count === 1
                        ? t("enrollment:wait.one", { host: label })
                        : t("enrollment:wait.many", { n: count })
                }
                action={
                    <Button asChild size="sm">
                        <Link to={hostHref(projectSlug, first.id)}>{t("enrollment:wait.open")}</Link>
                    </Button>
                }
                onDismiss={dismiss}
            />
        );
    }

    if (state.kind === "stale") {
        return (
            <Frame
                tone="warning"
                icon={<Clock className="text-warning" />}
                title={t("enrollment:wait.stale")}
                description={t("enrollment:wait.staleHint")}
                onDismiss={dismiss}
            />
        );
    }

    return (
        <Frame
            tone="info"
            icon={<StateSign state="running" className="size-4" />}
            title={t("enrollment:wait.waiting")}
            description={t("enrollment:wait.waitingHint")}
            onDismiss={dismiss}
        />
    );
}

function Frame({
    tone,
    icon,
    title,
    description,
    action,
    onDismiss,
}: {
    tone: "info" | "success" | "warning";
    icon?: React.ReactNode;
    title: string;
    description?: string;
    action?: React.ReactNode;
    onDismiss: () => void;
}) {
    const t = useT();
    return (
        <div className="px-4 pt-3 md:px-8">
            <Alert
                data-testid="enrollment-wait-banner"
                tone={tone}
                icon={icon}
                title={title}
                action={
                    <div className="flex items-center gap-1">
                        {action}
                        <Button size="icon-sm" variant="ghost" aria-label={t("common:actions.dismiss")} onClick={onDismiss}>
                            <X />
                        </Button>
                    </div>
                }
            >
                {description}
            </Alert>
        </div>
    );
}

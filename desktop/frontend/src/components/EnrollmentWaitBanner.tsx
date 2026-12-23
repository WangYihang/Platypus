import { useEffect, useState } from "react";
import { Clock, X } from "lucide-react";
import { Link, useSearchParams } from "react-router-dom";

import { type Host, listHostPage } from "../lib/api";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { Alert } from "@/components/ui/alert";
import { hostHref } from "@/layout/nav";
import { hostName } from "@/lib/hostName";
import { useT } from "@/i18n";

// EnrollmentWaitBanner is the "did my agent show up yet?" affordance
// shown above Fleet after a user has just generated an install
// command. Without it, the path "Generate command → run on box → ???
// → check Fleet" left the user wondering whether anything happened —
// no signal that we're actively watching, no confirmation when the
// agent dialled back.
//
// Activates only when the URL carries `?await=enroll`. Every 3s it asks
// for the newest hosts and switches into a green "agent enrolled" state
// once one is newer than those there on mount. After 90s without any new
// host the wording gracefully degrades to a "still waiting" message, so a
// user who walks away comes back to honest copy.
//
// The component intentionally has no fetch error handling beyond
// silently resetting the spinner — if the API is failing, the rest
// of Fleet will surface the same error in its own toast.

const POLL_MS = 3000;
const STALE_AFTER_MS = 90_000;

interface Props {
    projectID: string;
    projectSlug: string;
}

type State = { kind: "waiting" | "stale" } | { kind: "arrived"; first: Host; count: number };

const NEWEST = { sort: "first_seen", desc: true };

export default function EnrollmentWaitBanner({ projectID, projectSlug }: Props) {
    const t = useT();
    const [params, setParams] = useSearchParams();
    const active = params.get("await") === "enroll";

    const [state, setState] = useState<State | null>(null);

    useEffect(() => {
        if (!active) {
            // Synchronising with a polling loop. The reset is the teardown half.
            // oxlint-disable-next-line react/set-state-in-effect
            setState(null);
            return;
        }
        let cancelled = false;
        const startedAt = Date.now();
        // When the newest host there on mount was first seen.
        let newest: number | undefined;
        const tick = async () => {
            try {
                const { items } = await listHostPage(projectID, NEWEST);
                if (cancelled) return;
                const seen = (h: Host) => Date.parse(h.first_seen_at);
                if (newest === undefined) {
                    newest = items[0] ? seen(items[0]) : 0;
                    setState({ kind: "waiting" });
                    return;
                }
                const since = newest;
                const newHosts = items.filter((h) => seen(h) > since);
                const [first] = newHosts;
                if (first) {
                    setState({ kind: "arrived", first, count: newHosts.length });
                    window.clearInterval(id);
                } else if (Date.now() - startedAt > STALE_AFTER_MS) {
                    setState({ kind: "stale" });
                }
            } catch {
                /* network blip — next tick will retry */
            }
        };
        const id = window.setInterval(() => void tick(), POLL_MS);
        void tick();
        return () => {
            cancelled = true;
            window.clearInterval(id);
        };
    }, [active, projectID]);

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
            icon={<Spinner className="text-info" />}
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

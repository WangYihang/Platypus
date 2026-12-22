import { useEffect, useRef, useState } from "react";
import { Clock, X } from "lucide-react";
import { Link, useSearchParams } from "react-router-dom";

import { Host, listHosts } from "../lib/api";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { Alert } from "@/components/ui/alert";

// EnrollmentWaitBanner is the "did my agent show up yet?" affordance
// shown above Fleet after a user has just generated an install
// command. Without it, the path "Generate command → run on box → ???
// → check Fleet" left the user wondering whether anything happened —
// no signal that we're actively watching, no confirmation when the
// agent dialled back.
//
// Activates only when the URL carries `?await=enroll`. On mount it
// snapshots the current host count; thereafter it polls listHosts
// every 3s and switches into a green "X new agent(s) enrolled" state
// once the count grows. After 90s without any new host the wording
// gracefully degrades to a "still waiting" message — so a user who
// walks away comes back to honest copy rather than a cheery green
// banner that's been lying for an hour.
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

type State =
    | { kind: "waiting"; baselineCount: number; startedAt: number }
    | { kind: "arrived"; baselineCount: number; newHosts: Host[] }
    | { kind: "stale"; baselineCount: number };

export default function EnrollmentWaitBanner({ projectID, projectSlug }: Props) {
    const [params, setParams] = useSearchParams();
    const active = params.get("await") === "enroll";

    const [state, setState] = useState<State | null>(null);
    const initial = useRef(true);

    // Reset when the active flag flips. We keep the ref so multiple
    // poll cycles can compare against the same baseline.
    useEffect(() => {
        if (!active) {
            // Synchronising with a polling loop. The reset is the teardown half.
            // oxlint-disable-next-line react/set-state-in-effect
            setState(null);
            initial.current = true;
            return;
        }
        let cancelled = false;
        const tick = async () => {
            try {
                const hosts = await listHosts(projectID);
                if (cancelled) return;
                if (initial.current) {
                    initial.current = false;
                    setState({
                        kind: "waiting",
                        baselineCount: hosts.length,
                        startedAt: Date.now(),
                    });
                    return;
                }
                setState((prev) => {
                    if (!prev) return prev;
                    if (prev.kind === "arrived") return prev;
                    if (hosts.length > prev.baselineCount) {
                        const newHosts = hosts.slice(prev.baselineCount);
                        return {
                            kind: "arrived",
                            baselineCount: prev.baselineCount,
                            newHosts,
                        };
                    }
                    if (
                        prev.kind === "waiting" &&
                        Date.now() - prev.startedAt > STALE_AFTER_MS
                    ) {
                        return { kind: "stale", baselineCount: prev.baselineCount };
                    }
                    return prev;
                });
            } catch {
                /* network blip — next tick will retry */
            }
        };
        void tick();
        const id = window.setInterval(tick, POLL_MS);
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
        const first = state.newHosts[0];
        const label =
            first.primary_alias || first.hostname || first.machine_id?.slice(0, 12) || "new host";
        const hostHref = `/projects/${projectSlug}/hosts/${first.id}/files`;
        return (
            <Frame
                tone="success"
                title={
                    state.newHosts.length === 1
                        ? `Agent ${label} enrolled`
                        : `${state.newHosts.length} agents enrolled`
                }
                action={
                    <Button asChild size="sm">
                        <Link to={hostHref}>Open host</Link>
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
                title="Still waiting for an agent"
                description="No new host has dialled back yet. Re-run the install command on the target machine, or check that the network can reach this server."
                onDismiss={dismiss}
            />
        );
    }

    return (
        <Frame
            tone="info"
            icon={<Spinner className="text-info" />}
            title="Waiting for an agent to enroll"
            description="Run the install command on the target machine. New hosts appear here automatically, usually within 10 seconds."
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
                        <Button size="icon-sm" variant="ghost" aria-label="Dismiss" onClick={onDismiss}>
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

import { TriangleAlert, X } from "lucide-react";
import { useCallback, useEffect, useState } from "react";

import { Button } from "@/components/ui/button";
import { type TextKey, useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import { getSessionUser } from "@/lib/auth";
import { type HostActPayload, NotifyEvent, onNotify } from "@/lib/notify";
import { clockTime } from "@/lib/time";

import { Strip } from "./ShareBar";
import { withAct } from "./acts";

/** What others do to the host of something that is open, above it. */
export default function ActStrips({ acts = [], onClose }: { acts?: HostActPayload[]; onClose: () => void }) {
    const t = useT();
    return acts.map((act, i) => (
        <Strip
            key={`${act.at} ${act.action} ${act.target}`}
            className="bg-warning-soft"
            icon={<TriangleAlert className="text-warning" />}
            buttons={i > 0 ? undefined : () => (
                <Button size="icon-xs" variant="ghost" aria-label={t("share:actClose")} onClick={onClose}>
                    <X className="size-3.5!" />
                </Button>
            )}
        >
            <Act act={act} />
        </Strip>
    ));
}

/** Acts that end what is open on the host. */
const ENDING = new Set(["restart_host", "upgrade_agent", "stop_agent", "remove_host", "archive_host"]);

/** Who did it, below the reason why something ended. */
export function EndedByAct({ acts }: { acts: HostActPayload[] }) {
    const act = acts.findLast((a) => ENDING.has(a.action));
    return act && <p><Act act={act} /></p>;
}

const ACTS: Record<string, TextKey> = {
    restart_service: "share:act.restart_service",
    stop_service: "share:act.stop_service",
    restart_container: "share:act.restart_container",
    stop_container: "share:act.stop_container",
    delete_container: "share:act.delete_container",
    install_updates: "share:act.install_updates",
    restart_host: "share:act.restart_host",
    upgrade_agent: "share:act.upgrade_agent",
    stop_agent: "share:act.stop_agent",
    remove_host: "share:act.remove_host",
    archive_host: "share:act.archive_host",
};

/** Whether act is one of somebody else that this version has words for. */
export const isForUser = (act: HostActPayload) => act.action in ACTS && act.user_id !== getSessionUser()?.id;

/** What others do to a host while something is open there, also after it ended, and what forgets that. */
export function useActsOn(hostID: string, open: boolean): [HostActPayload[], () => void] {
    const [acts, setActs] = useState<HostActPayload[]>([]);
    useEffect(() => {
        if (!open) return;
        const stop = onNotify(NotifyEvent.HostAct, (data) => {
            const act = data as HostActPayload;
            if (act.host_id === hostID && isForUser(act)) setActs((before) => withAct(before, act));
        });
        return stop;
    }, [hostID, open]);
    return [acts, useCallback(() => setActs([]), [])];
}

function Act({ act }: { act: HostActPayload }) {
    return (
        <Trans
            k={ACTS[act.action]!}
            values={{ time: clockTime(act.at) ?? "" }}
            parts={{ name: <strong className="font-medium">{act.username}</strong>, target: <span className="font-mono">{act.target}</span> }}
        />
    );
}

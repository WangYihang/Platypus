import { Check, TriangleAlert, X } from "lucide-react";
import { type ReactNode, useCallback, useEffect, useState } from "react";

import { Button } from "@/components/ui/button";
import { type TextKey, useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import { getSessionUser } from "@/lib/auth";
import { type HostActPayload, NotifyEvent, onNotify } from "@/lib/notify";
import { clockTime } from "@/lib/time";

import { Strip } from "./ShareBar";
import { type ShownAct, useShown, withAct, withEnd } from "./acts";

/** What others do to the host of something that is open, above it. */
export default function ActStrips({ acts, onClose }: { acts?: ShownAct[]; onClose: () => void }): ReactNode {
    const t = useT();
    return useShown(acts).map((act, i) => (
        <Strip
            key={`${act.at} ${act.action} ${act.target}`}
            className={act.end === "done" ? undefined : "bg-warning-soft"}
            icon={act.end === "done" ? <Check className="text-success" /> : <TriangleAlert className="text-warning" />}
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

/** Who did it, below the reason why something ended, unless strips on the same page say it. */
export function EndedByAct({ acts, strips }: { acts: ShownAct[]; strips?: ShownAct[] }) {
    const shown = useShown(acts);
    const told = useShown(strips);
    const act = acts.findLast((a) => ENDING.has(a.action) && (a.end === "done" || (!a.end && shown.includes(a))));
    return act && !told.some((a) => a.at === act.at && a.action === act.action) && <p><Act act={act} /></p>;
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

const DONE: Record<string, TextKey> = {
    restart_service: "share:actDone.restart_service",
    stop_service: "share:actDone.stop_service",
    restart_container: "share:actDone.restart_container",
    stop_container: "share:actDone.stop_container",
    delete_container: "share:actDone.delete_container",
    install_updates: "share:actDone.install_updates",
    restart_host: "share:actDone.restart_host",
    upgrade_agent: "share:actDone.upgrade_agent",
    stop_agent: "share:actDone.stop_agent",
    remove_host: "share:actDone.remove_host",
    archive_host: "share:actDone.archive_host",
};

const FAILED: Record<string, TextKey> = {
    restart_service: "share:actFailed.restart_service",
    stop_service: "share:actFailed.stop_service",
    restart_container: "share:actFailed.restart_container",
    stop_container: "share:actFailed.stop_container",
    delete_container: "share:actFailed.delete_container",
    install_updates: "share:actFailed.install_updates",
    restart_host: "share:actFailed.restart_host",
    upgrade_agent: "share:actFailed.upgrade_agent",
    stop_agent: "share:actFailed.stop_agent",
    remove_host: "share:actFailed.remove_host",
    archive_host: "share:actFailed.archive_host",
};

/** Whether act is one of somebody else that this version has words for. */
export const isForUser = (act: HostActPayload) => act.action in ACTS && act.user_id !== getSessionUser()?.id;

/** What others do to a host while something is open there, also after it ended, and what forgets that. */
export function useActsOn(hostID: string, open: boolean): [ShownAct[], () => void] {
    const [acts, setActs] = useState<ShownAct[]>([]);
    useEffect(() => onNotify(NotifyEvent.HostActEnded, (data) => setActs((before) => withEnd(before, data as HostActPayload))), []);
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
            k={(act.end === "done" ? DONE : act.end === "failed" ? FAILED : ACTS)[act.action]!}
            values={{ time: clockTime(act.at) ?? "" }}
            parts={{ name: <strong className="font-medium">{act.username}</strong>, target: <span className="font-mono">{act.target}</span> }}
        />
    );
}

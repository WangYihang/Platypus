import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import ConfirmDialog from "@/components/ConfirmDialog";
import { Button } from "@/components/ui/button";
import { useCurrentProject } from "@/layout/ProjectShell";
import { type AlertMute, endAlertMute, moveAlertMuteEnd } from "@/lib/api";
import { muteState } from "@/lib/mutes";
import { qk } from "@/lib/queryKeys";
import { useT } from "@/i18n";

import { MoveEndDialog } from "./later";
import { at } from "./words";

// MuteActions are the buttons to end a mute at another time, or now. One
// that has not begun is taken back.
export default function MuteActions({ mute: m }: { mute: AlertMute }) {
    const t = useT();
    const { id: projectID } = useCurrentProject();
    const client = useQueryClient();
    const [asking, setAsking] = useState<"move" | "end">();
    const planned = muteState(m) === "planned";
    const reload = () => client.invalidateQueries({ queryKey: qk.alerts(projectID) });

    async function end() {
        try {
            await endAlertMute(projectID, m.id);
            toast.success(t(planned ? "alerts:mute.canceled" : "alerts:mute.ended"));
        } finally {
            void reload();
        }
    }

    async function move(ends: number) {
        await moveAlertMuteEnd(projectID, m.id, ends);
        toast.success(t("alerts:mute.moved", { time: at(ends) }));
        void reload();
    }

    return (
        <span className="flex flex-wrap gap-1.5 md:flex-nowrap md:justify-end">
            <Button size="sm" variant="outline" onClick={() => setAsking("move")}>
                {t("alerts:mute.moveEnd")}
            </Button>
            <Button size="sm" variant="outline" onClick={() => setAsking("end")}>
                {t(planned ? "alerts:mute.cancel" : "alerts:mute.end")}
            </Button>
            {asking === "move" && <MoveEndDialog mute={m} planned={planned} onMove={move} onClose={() => setAsking(undefined)} />}
            <ConfirmDialog
                open={asking === "end"}
                onOpenChange={(open) => !open && setAsking(undefined)}
                title={t(planned ? "alerts:mute.cancelTitle" : "alerts:mute.endTitle")}
                description={t(planned ? "alerts:mute.cancelNote" : "alerts:mute.endNote")}
                confirmLabel={t(planned ? "alerts:mute.cancel" : "alerts:mute.end")}
                onConfirm={end}
            />
        </span>
    );
}

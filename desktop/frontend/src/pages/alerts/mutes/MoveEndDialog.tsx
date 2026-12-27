import { useState } from "react";

import FormDialog from "@/components/FormDialog";
import type { AlertMute } from "@/lib/api";
import { useT } from "@/i18n";

import { span } from "./words";
import { endOf, type Length, LengthField, MOST } from "./times";

// MoveEndDialog asks for another end of a mute; planned is one that has not begun.
export default function MoveEndDialog({ mute: m, planned, onMove, onClose }: { mute: AlertMute; planned: boolean; onMove: (ends: number) => Promise<void>; onClose: () => void }) {
    const t = useT();
    const [length, setLength] = useState<Length>({ hours: "at", at: m.ends_at_ms });
    const [opened] = useState(Date.now);
    const from = planned ? m.starts_at_ms : opened;
    return (
        <FormDialog
            open
            onOpenChange={(open) => !open && onClose()}
            title={t("alerts:mute.moveEnd")}
            description={t(planned ? "alerts:mute.moveEndPlanned" : "alerts:mute.moveEndNote")}
            onSubmit={async (here) => {
                await onMove(endOf(length, planned ? m.starts_at_ms : Date.now()));
                if (here()) onClose();
            }}
        >
            <LengthField
                value={length}
                from={from}
                max={m.starts_at_ms + MOST}
                hint={t("alerts:mute.fromTo", span(m.starts_at_ms, endOf(length, from)))}
                onChange={setLength}
            />
        </FormDialog>
    );
}

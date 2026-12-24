import { type ReactNode, createContext, useContext, useEffect, useRef, useState } from "react";

import { cn } from "@/lib/cn";
import {
    type Pace,
    type TransferSamples,
    formatTimeLeft,
    sampleTransfers,
    totalPace,
    transferPace,
} from "@/lib/transferPace";
import { TERMINAL_STATUSES, type TransferItem, formatBytesPerSec } from "@/lib/transfers";
import { useT } from "@/i18n";

const SamplesContext = createContext<TransferSamples>({});

/** Samples the running rows once a second, for every pace beneath it. */
export function TransferPaceProvider({ rows, children }: { rows: TransferItem[]; children: ReactNode }) {
    const [samples, setSamples] = useState<TransferSamples>({});
    const latest = useRef(rows);
    useEffect(() => {
        latest.current = rows;
    }, [rows]);
    const active = rows.some((it) => it.status === "running");
    useEffect(() => {
        if (!active) return;
        const id = window.setInterval(
            () => setSamples((prev) => sampleTransfers(prev, latest.current, Date.now())),
            1000,
        );
        return () => window.clearInterval(id);
    }, [active]);
    return <SamplesContext.Provider value={samples}>{children}</SamplesContext.Provider>;
}

/** The speed and time left of a transfer: "18 MB/s · 1m 40s left". */
export default function TransferPace({ it }: { it: TransferItem }) {
    const samples = useContext(SamplesContext);
    const pace = transferPace(it, samples[it.id]);
    // Too small or too short to have had a speed.
    if (pace.speed === null && TERMINAL_STATUSES.has(it.status)) return null;
    return <PaceText pace={pace} />;
}

/** The speed of all that runs. */
export function TotalPace({ rows }: { rows: TransferItem[] }) {
    return <PaceText pace={totalPace(rows, useContext(SamplesContext))} />;
}

// The line keeps its height while there is nothing to say.
function PaceText({ pace: { speed, secondsLeft, stalled } }: { pace: Pace }) {
    const t = useT();
    return (
        <span
            data-testid="transfer-pace"
            className={cn("inline-block min-h-lh whitespace-nowrap tabular-nums", stalled && "text-warning")}
        >
            {stalled
                ? t("layout:transfers.stalled")
                : [speed && formatBytesPerSec(speed), secondsLeft !== null && formatTimeLeft(secondsLeft)]
                      .filter(Boolean)
                      .join(" · ")}
        </span>
    );
}

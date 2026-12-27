import { type ReactNode, useState } from "react";
import { Info } from "lucide-react";

import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import { palette } from "@/layout/theme";

import { LATENCIES } from "./latency";
import { WIDTHS } from "./lines";

const Line = ({ color, width = 2, dashed = false }: { color: string; width?: number; dashed?: boolean }) => (
    <svg aria-hidden width={18} height={10} className="shrink-0">
        <path d="M0,5h18" stroke={color} strokeWidth={width} strokeDasharray={dashed ? "4 3" : undefined} />
    </svg>
);

const Row = ({ label, children }: { label: string; children: ReactNode }) => (
    <div className="flex gap-3">
        <dt className="w-12 shrink-0">{label}</dt>
        <dd className="flex flex-wrap gap-x-3 whitespace-nowrap tabular-nums *:flex *:items-center *:gap-1.5">{children}</dd>
    </div>
);

/** What the colours and widths of the lines mean. */
function Meaning({ traffic }: { traffic: boolean }) {
    const t = useT();
    return (
        <dl className="space-y-1 text-[11px] leading-4 text-text-secondary">
            <Row label={t("topology:legend.latency")}>
                {LATENCIES.map(({ color, text }, i) => (
                    <span key={text}>
                        <Line color={color} />
                        {text}
                        {i === LATENCIES.length - 1 && " ms"}
                    </span>
                ))}
            </Row>
            {traffic && (
                <Row label={t("topology:legend.traffic")}>
                    {WIDTHS.map(({ width, from }) => (
                        <span key={width}>
                            <Line color={LATENCIES[0]!.color} width={width} />
                            {from ?? t("topology:legend.little")}
                        </span>
                    ))}
                </Row>
            )}
            <Row label={t("topology:legend.state")}>
                <span>
                    <Line color={palette.danger} dashed />
                    {t("topology:legend.broken")}
                </span>
                <span>
                    <Line color={palette.textMuted} dashed />
                    {t("common:host.offline")}
                </span>
            </Row>
        </dl>
    );
}

/** In the free corner beside the server or, without room, behind a button. */
export default function Legend({ roomy, traffic }: { roomy: boolean; traffic: boolean }) {
    const t = useT();
    const [open, setOpen] = useState(false);
    if (roomy) {
        return (
            <div className="pointer-events-none absolute top-3 left-3">
                <Meaning traffic={traffic} />
            </div>
        );
    }
    return (
        // Up to the buttons on the right.
        <div className="pointer-events-none absolute top-3 right-14 left-3">
            <Button variant="ghost" size="icon-sm" className="pointer-events-auto text-text-secondary" aria-expanded={open} aria-label={t("topology:legend.title")} title={t("topology:legend.title")} onClick={() => setOpen(!open)}>
                <Info />
            </Button>
            {open && (
                <div className="mt-1 w-fit rounded-md border bg-popover p-3">
                    <Meaning traffic={traffic} />
                </div>
            )}
        </div>
    );
}

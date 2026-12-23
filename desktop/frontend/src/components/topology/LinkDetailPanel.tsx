// LinkDetailPanel — right-side Sheet for an edge. Shows its
// counters + RTT, plus a "load last hour" button that queries the
// history stats endpoint and renders it with recharts.

import { Suspense, useState } from "react";

import { Button } from "@/components/ui/button";
import {
    Sheet,
    SheetContent,
    SheetDescription,
    SheetHeader,
    SheetTitle,
} from "@/components/ui/sheet";
import { Separator } from "@/components/ui/separator";
import { Skeleton } from "@/components/ui/skeleton";

import { palette } from "../../layout/theme";
import { TopologyLink, LinkHistoryPoint, fetchLinkHistory } from "../../lib/api";
import DataList from "@/components/DataList";
import InlineError from "@/components/InlineError";
import { lazyPart } from "@/components/lazyPart";
import { locale, useT } from "@/i18n";

import { rttText } from "./quality";

// Fetched when the history is, not with the graph.
const LinkRateChart = lazyPart(() => import("./LinkRateChart"));

export interface LinkDetailPanelProps {
    projectId: string;
    link: TopologyLink | null;
    /** The names of its two ends. */
    ends: readonly [string, string];
    onClose: () => void;
}

function formatBytes(n: number): string {
    if (n < 1024) return `${n} B`;
    if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KiB`;
    if (n < 1024 * 1024 * 1024) return `${(n / (1024 * 1024)).toFixed(1)} MiB`;
    return `${(n / (1024 * 1024 * 1024)).toFixed(2)} GiB`;
}

export default function LinkDetailPanel({
    projectId,
    link,
    ends,
    onClose,
}: LinkDetailPanelProps) {
    const t = useT();
    const [history, setHistory] = useState<LinkHistoryPoint[] | null>(null);
    const [historyError, setHistoryError] = useState<unknown>(null);
    const [historyLoading, setHistoryLoading] = useState(false);

    const rtt = rttText(link?.rtt_ns);

    async function loadHistory() {
        if (!link) return;
        setHistoryLoading(true);
        setHistoryError(null);
        try {
            const until = new Date();
            const since = new Date(until.getTime() - 60 * 60 * 1000);
            const pts = await fetchLinkHistory(projectId, link.a, link.b, {
                since,
                until,
                max: 300,
            });
            setHistory(pts);
        } catch (e) {
            setHistoryError(e);
        } finally {
            setHistoryLoading(false);
        }
    }

    return (
        <Sheet open={!!link} onOpenChange={(o) => !o && onClose()}>
            <SheetContent className="w-[420px] sm:max-w-[420px] overflow-y-auto">
                {link && (
                    <>
                        <SheetHeader>
                            <SheetTitle className="wrap-anywhere">
                                {ends[0]} ↔ {ends[1]}
                            </SheetTitle>
                            <SheetDescription>
                                {link.up ? t("topology:link.up") : t("topology:link.down")}
                                {rtt && ` · ${t("topology:link.rtt", { time: rtt })}`}
                            </SheetDescription>
                        </SheetHeader>

                        <div className="px-4 pb-4 space-y-4 text-sm" style={{ color: palette.textPrimary }}>
                            {/* A link that nothing counts has no totals, not empty ones. */}
                            {link.bytes_in + link.bytes_out + link.msgs_in + link.msgs_out > 0 && (
                                <>
                                    <DataList
                                        items={[
                                            { label: t("topology:link.bytesIn"), value: formatBytes(link.bytes_in) },
                                            { label: t("topology:link.bytesOut"), value: formatBytes(link.bytes_out) },
                                            { label: t("topology:link.messagesIn"), value: link.msgs_in.toLocaleString(locale()) },
                                            { label: t("topology:link.messagesOut"), value: link.msgs_out.toLocaleString(locale()) },
                                        ]}
                                    />

                                    <Separator />
                                </>
                            )}

                            <section>
                                <div className="flex items-center justify-between mb-2">
                                    <span className="text-xs" style={{ color: palette.textMuted }}>{t("topology:link.lastHour")}</span>
                                    <Button size="sm" variant="outline" onClick={loadHistory} loading={historyLoading}>
                                        {history ? t("topology:link.reload") : t("topology:link.load")}
                                    </Button>
                                </div>
                                <InlineError error={historyError} />
                                {history && history.length > 0 && (
                                    <div className="h-36">
                                        <Suspense fallback={<Skeleton className="size-full" />}>
                                            <LinkRateChart history={history} />
                                        </Suspense>
                                    </div>

                                )}
                                {history && history.length === 0 && (
                                    <p className="text-xs" style={{ color: palette.textMuted }}>
                                        {t("topology:link.noSamples")}
                                    </p>
                                )}
                            </section>
                        </div>
                    </>
                )}
            </SheetContent>
        </Sheet>
    );
}

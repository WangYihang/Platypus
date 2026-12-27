import DataList from "@/components/DataList";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { useT } from "@/i18n";
import type { TopologyLink } from "@/lib/api";

import { hopText } from "./hops";
import { rateText, rttText, type Traffic } from "./quality";

interface Props {
    link: TopologyLink | null;
    /** The names of its two ends. */
    ends: readonly [string, string];
    /** The first end is a host: the time is that of the whole way. */
    through?: boolean;
    /** That of this line alone, if it is known. */
    alone?: number;
    /** Where it is measured: between the server and a host. */
    traffic?: Traffic;
    onClose: () => void;
}

// LinkDetailPanel is what the topology says about a connection, beside the
// graph.
export default function LinkDetailPanel({ link, ends, through, alone, traffic, onClose }: Props) {
    const t = useT();
    const rtt = rttText(link?.rtt_ns);
    return (
        <Sheet open={!!link} onOpenChange={(open) => !open && onClose()}>
            <SheetContent className="w-[420px] sm:max-w-[420px] overflow-y-auto">
                {link && (
                    <>
                        <SheetHeader>
                            <SheetTitle className="wrap-anywhere">
                                {ends[0]} ↔ {ends[1]}
                            </SheetTitle>
                            <SheetDescription>
                                {link.up ? t("topology:link.up") : t("topology:link.down")}
                                {rtt && ` · ${through ? t("topology:link.rttServer", { time: rtt, host: ends[1] }) : t("topology:link.rtt", { time: rtt })}`}
                                {through && alone && ` · ${t("topology:link.rttAlone", { time: hopText(alone, true) })}`}
                            </SheetDescription>
                        </SheetHeader>
                        {traffic && (
                            <DataList
                                className="px-4 pb-4 text-sm"
                                items={[
                                    { label: t("topology:machine.toHost"), value: rateText(traffic.to_host) },
                                    { label: t("topology:machine.fromHost"), value: rateText(traffic.from_host) },
                                ]}
                            />
                        )}
                    </>
                )}
            </SheetContent>
        </Sheet>
    );
}

// MachineDetailPanel — right-side Sheet that shows full host info
// when a compound machine node is selected on the graph.

import { useMemo } from "react";
import { Badge } from "@/components/ui/badge";
import {
    Sheet,
    SheetContent,
    SheetDescription,
    SheetHeader,
    SheetTitle,
} from "@/components/ui/sheet";
import { Separator } from "@/components/ui/separator";
import { TopologyMachine, TopologySession } from "@/lib/api";
import { fromNowPrecise } from "@/lib/time";
import DataList from "@/components/DataList";
import OsName from "@/components/OsName";
import StatusDot from "@/components/StatusDot";
import { useT } from "@/i18n";

interface Props {
    machine: TopologyMachine | null;
    liveSessions: TopologySession[];
    onClose: () => void;
}

export default function MachineDetailPanel({
    machine,
    liveSessions,
    onClose,
}: Props) {
    const t = useT();
    const sys = machine?.sys_info;
    const isUp = useMemo(() => liveSessions.length > 0, [liveSessions]);

    return (
        <Sheet open={!!machine} onOpenChange={(open) => !open && onClose()}>
            <SheetContent className="w-[420px] sm:max-w-[420px] overflow-y-auto">
                {machine && (
                    <>
                        <SheetHeader className="mb-6">
                            <div className="flex items-center gap-2 mb-1">
                                <StatusDot
                                    tone={isUp ? "success" : "neutral"}
                                    title={isUp ? t("topology:machine.connected") : t("topology:machine.notConnected")}
                                />
                                <SheetTitle className="text-lg">
                                    {machine.hostname || machine.host_id.slice(0, 12)}
                                </SheetTitle>
                            </div>
                            <SheetDescription className="flex items-center gap-2">
                                <Badge className="font-mono">
                                    {machine.host_id.slice(0, 8)}
                                </Badge>
                                <span>•</span>
                                <span>{t("topology:machine.sessions", { count: liveSessions.length })}</span>
                            </SheetDescription>
                        </SheetHeader>

                        <div className="space-y-8">
                            <section>
                                <h3 className="text-sm font-medium mb-4">{t("topology:machine.info")}</h3>
                                <DataList
                                    items={[
                                    { label: t("topology:machine.os"), value: <OsName host={{ ...sys, os: machine.os }} /> },
                                    { label: t("topology:machine.kernel"), value: sys?.kernel_version },
                                    { label: t("topology:machine.lastSeen"), value: fromNowPrecise(machine.last_seen_at) },
                                    ]}
                                />
                            </section>

                            {(sys?.mem_total_bytes ?? 0) > 0 && (
                                <>
                                    <Separator />
                                    <section>
                                        <h3 className="text-sm font-medium mb-3">
                                            {t("topology:machine.hardware")}
                                        </h3>
                                        <DataList
                                            items={[
                                                    { label: t("topology:machine.memory"), value: `${((sys?.mem_total_bytes ?? 0) / 1024 / 1024 / 1024).toFixed(1)} GiB` },
                                                    { label: t("topology:machine.uptime"), value: t("topology:machine.hours", { n: ((sys?.uptime_seconds ?? 0) / 3600).toFixed(1) }) },
                                            ]}
                                        />
                                    </section>
                                </>
                            )}
                        </div>
                    </>
                )}
            </SheetContent>
        </Sheet>
    );
}

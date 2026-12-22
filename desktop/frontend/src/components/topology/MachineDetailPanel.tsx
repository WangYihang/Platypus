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

interface Props {
    machine: TopologyMachine | null;
    liveSessions: TopologySession[];
    onClose: () => void;
}

const UP = { tone: "success", title: "Connected" } as const;
const DOWN = { tone: "neutral", title: "Not connected" } as const;

export default function MachineDetailPanel({
    machine,
    liveSessions,
    onClose,
}: Props) {
    const sys = machine?.sys_info;
    const isUp = useMemo(() => liveSessions.length > 0, [liveSessions]);

    return (
        <Sheet open={!!machine} onOpenChange={(open) => !open && onClose()}>
            <SheetContent className="w-[420px] sm:max-w-[420px] overflow-y-auto">
                {machine && (
                    <>
                        <SheetHeader className="mb-6">
                            <div className="flex items-center gap-2 mb-1">
                                <StatusDot {...(isUp ? UP : DOWN)} />
                                <SheetTitle className="text-lg">
                                    {machine.hostname || machine.host_id.slice(0, 12)}
                                </SheetTitle>
                            </div>
                            <SheetDescription className="flex items-center gap-2">
                                <Badge className="font-mono">
                                    {machine.host_id.slice(0, 8)}
                                </Badge>
                                <span>•</span>
                                <span>{liveSessions.length} active sessions</span>
                            </SheetDescription>
                        </SheetHeader>

                        <div className="space-y-8">
                            <section>
                                <h3 className="text-sm font-medium mb-4">Host Information</h3>
                                <DataList
                                    items={[
                                    { label: "OS", value: <OsName host={{ ...sys, os: machine.os }} /> },
                                    { label: "Kernel", value: sys?.kernel_version },
                                    { label: "Last Seen", value: fromNowPrecise(machine.last_seen_at) },
                                    ]}
                                />
                            </section>

                            {(sys?.mem_total_bytes ?? 0) > 0 && (
                                <>
                                    <Separator />
                                    <section>
                                        <h3 className="text-sm font-medium mb-3">
                                            Hardware
                                        </h3>
                                        <DataList
                                            items={[
                                                    { label: "Total RAM", value: `${((sys?.mem_total_bytes ?? 0) / 1024 / 1024 / 1024).toFixed(1)} GiB` },
                                                    { label: "Uptime", value: `${((sys?.uptime_seconds ?? 0) / 3600).toFixed(1)} hours` },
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

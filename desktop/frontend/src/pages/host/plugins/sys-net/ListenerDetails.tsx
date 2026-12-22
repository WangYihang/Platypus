import DataList from "@/components/DataList";
import type { Listener } from "@/lib/api";

import { list, text } from "../shared/details";
import { containerLabel, unitLabel } from "./listenerColumns";

// ListenerDetails are the processes behind a port, in full.
export default function ListenerDetails({ listener: l }: { listener: Listener }) {
    if (l.owners.length === 0) return <p className="text-sm text-text-secondary">No process was found for this port.</p>;
    // Workers share the socket of the process that made it, and only that
    // one is listed.
    const hidden = l.processes - l.owners.length;
    return (
        <div className="grid gap-4">
            {l.owners.map((o) => (
                <DataList
                    key={o.pid}
                    items={[
                        { label: "Process", value: `${o.name} (${o.pid}), started by ${o.ppid}` },
                        { label: "User", value: o.user },
                        ...list("Program", o.exe ? [o.exe] : null),
                        ...list("Command", o.command ? [o.command_truncated ? `${o.command} … (cut)` : o.command] : null),
                        ...text("Service", unitLabel(o.unit)),
                        ...text("Container", containerLabel(o)),
                    ]}
                />
            ))}
            {hidden > 0 && (
                <p className="text-sm text-text-secondary">
                    {hidden === 1 ? "1 more process has" : `${hidden} more processes have`} this port open.
                </p>
            )}
        </div>
    );
}

import DataList from "@/components/DataList";
import type { Listener } from "@/lib/api";

import { list, text } from "../shared/details";
import { containerLabel, unitLabel } from "./listenerColumns";
import { useT } from "@/i18n";

// ListenerDetails are the processes behind a port, in full.
export default function ListenerDetails({ listener: l }: { listener: Listener }) {
    const t = useT();
    if (l.owners.length === 0) return <p className="text-sm text-text-secondary">{t("system:network.noProcess")}</p>;
    // Workers share the socket of the process that made it, and only that
    // one is listed.
    const hidden = l.processes - l.owners.length;
    return (
        <div className="grid gap-4">
            {l.owners.map((o) => (
                <DataList
                    key={o.pid}
                    items={[
                        { label: t("system:columns.process"), value: t("system:network.processOf", { name: o.name, pid: o.pid, parent: o.ppid }) },
                        { label: t("system:columns.user"), value: o.user },
                        ...list(t("system:columns.program"), o.exe ? [o.exe] : null),
                        ...list(
                            t("system:columns.command"),
                            o.command ? [o.command_truncated ? t("system:network.cut", { command: o.command }) : o.command] : null,
                        ),
                        ...text(t("system:columns.service"), unitLabel(o.unit)),
                        ...text(t("system:columns.container"), containerLabel(o)),
                    ]}
                />
            ))}
            {hidden > 0 && (
                <p className="text-sm text-text-secondary">
                    {t("system:network.moreProcesses", { count: hidden })}
                </p>
            )}
        </div>
    );
}

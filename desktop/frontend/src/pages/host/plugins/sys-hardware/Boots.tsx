import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router-dom";

import DataList from "@/components/DataList";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import { Badge } from "@/components/ui/badge";
import { type HostBoot, listHostAuthEvents } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { fromNow } from "@/lib/time";

import type { PluginUIProps } from "../registry";
import { list, text } from "../shared/details";
import { linkClass } from "../shared/FileLink";
import HiddenValue from "../shared/HiddenValue";
import { pastBoots } from "./pastBoots";
import { taints } from "./parts";

const local = (ms: number) => new Date(ms).toLocaleString();
const when = (unix?: number) => unix && `${local(unix * 1000)}, ${fromNow(new Date(unix * 1000))}`;

export function RunningKernel({ boot: b = {} }: { boot?: HostBoot }) {
    return (
        <Section title="Running kernel">
            <DataList
                items={[
                    { label: "Kernel", value: <span className="font-mono">{b.kernel ?? "Not known"}</span> },
                    ...text("Started", when(b.booted_at_unix)),
                    ...text("Boot ID", b.boot_id && <span className="font-mono wrap-anywhere">{b.boot_id}</span>),
                    ...text("Command line", b.command_line && <HiddenValue value={b.command_line} />),
                    ...list("Installed", b.installed_kernels ?? null),
                    ...text("Waits for a reboot", when(b.reboot_required_unix)),
                    ...text("Tainted because", taints(b.taint).join("; ")),
                    ...text("Killed for memory", b.oom_kills && `${b.oom_kills} ${b.oom_kills === 1 ? "program" : "programs"}`),
                    ...list("Crash dumps", b.crash_dumps?.map((d) => `${d.path}  ${when(d.mtime_unix) ?? ""}`) ?? null),
                ]}
            />
        </Section>
    );
}

const SHOWN = 10;

// BootHistory is when the host started, from the logins that the server
// stores (#445).
export function BootHistory({ projectID, hostID, active }: Pick<PluginUIProps, "projectID" | "hostID" | "active">) {
    const query = useQuery({
        queryKey: [...qk.hostAuthEvents(projectID, hostID), "boots"],
        queryFn: async () =>
            pastBoots(
                ...(await Promise.all([
                    listHostAuthEvents(projectID, hostID, { kind: "boot" }),
                    listHostAuthEvents(projectID, hostID, { kind: "shutdown" }),
                ])),
            ),
        enabled: active,
    });
    const boots = query.data;
    return (
        <Section
            title="Starts"
            aside={
                <Link to="../logins?kind=boot" relative="path" className={linkClass}>
                    All in Logins
                </Link>
            }
        >
            {!boots ? (
                <StateView state="loading" what="the starts" error={query.error} onRetry={query.refetch} />
            ) : boots.length === 0 ? (
                <p className="text-text-secondary">The logs that were read have no start of this host.</p>
            ) : (
                <DataList
                    items={boots.slice(0, SHOWN).map((b) => ({
                        label: fromNow(new Date(b.ts_us / 1000)),
                        value: (
                            <span className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
                                {local(b.ts_us / 1000)}
                                {b.shutdown_us && (
                                    <span className="text-xs text-text-secondary">after a shutdown at {local(b.shutdown_us / 1000)}</span>
                                )}
                                {b.unexpected && (
                                    <Badge title="No shutdown is in the logs before this start: a crash, a power cut or a hard reset">
                                        No shutdown before
                                    </Badge>
                                )}
                            </span>
                        ),
                    }))}
                />
            )}
        </Section>
    );
}

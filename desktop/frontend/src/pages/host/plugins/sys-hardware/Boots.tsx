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
import { locale, t, useT } from "@/i18n";

const local = (ms: number) => new Date(ms).toLocaleString(locale());
const when = (unix?: number) => unix && t("system:hardware.kernel.when", { at: local(unix * 1000), ago: fromNow(new Date(unix * 1000)) });

export function RunningKernel({ boot: b = {} }: { boot?: HostBoot }) {
    const t = useT();
    return (
        <Section title={t("system:hardware.kernel.running")}>
            <DataList
                items={[
                    { label: t("system:hardware.kernel.title"), value: <span className="font-mono">{b.kernel ?? t("system:shared.notKnown")}</span> },
                    ...text(t("system:hardware.kernel.started"), when(b.booted_at_unix)),
                    ...text(t("system:hardware.kernel.bootID"), b.boot_id && <span className="font-mono wrap-anywhere">{b.boot_id}</span>),
                    ...text(t("system:hardware.kernel.commandLine"), b.command_line && <HiddenValue value={b.command_line} />),
                    ...list(t("system:hardware.kernel.installed"), b.installed_kernels ?? null),
                    ...text(t("system:hardware.kernel.waits"), when(b.reboot_required_unix)),
                    ...text(t("system:hardware.kernel.tainted"), taints(b.taint).join(t("system:shared.semicolon"))),
                    ...text(t("system:hardware.kernel.oom"), b.oom_kills && t("system:hardware.kernel.oomKills", { count: b.oom_kills })),
                    ...list(t("system:hardware.kernel.crashDumps"), b.crash_dumps?.map((d) => `${d.path}  ${when(d.mtime_unix) ?? ""}`) ?? null),
                ]}
            />
        </Section>
    );
}

const SHOWN = 10;

// BootHistory is when the host started, from the logins that the server
// stores (#445).
export function BootHistory({ projectID, hostID, active }: Pick<PluginUIProps, "projectID" | "hostID" | "active">) {
    const t = useT();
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
            title={t("system:hardware.starts.title")}
            aside={
                <Link to="../logins?kind=boot" relative="path" className={linkClass}>
                    {t("system:hardware.starts.all")}
                </Link>
            }
        >
            {!boots ? (
                <StateView state="loading" what={t("system:hardware.starts.these")} error={query.error} onRetry={query.refetch} />
            ) : boots.length === 0 ? (
                <p className="text-text-secondary">{t("system:hardware.starts.none")}</p>
            ) : (
                <DataList
                    items={boots.slice(0, SHOWN).map((b) => ({
                        label: fromNow(new Date(b.ts_us / 1000)),
                        value: (
                            <span className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
                                {local(b.ts_us / 1000)}
                                {b.shutdown_us && (
                                    <span className="text-xs text-text-secondary">{t("system:hardware.starts.afterShutdown", { at: local(b.shutdown_us / 1000) })}</span>
                                )}
                                {b.unexpected && (
                                    <Badge title={t("system:hardware.starts.unexpectedWhy")}>
                                        {t("system:hardware.starts.unexpected")}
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

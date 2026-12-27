// MachineDetailPanel is what the topology says about a host, beside the
// graph: its state, how it is connected, and its system.

import { ChevronRight } from "lucide-react";
import { Link } from "react-router-dom";

import DataList from "@/components/DataList";
import OsName from "@/components/OsName";
import StatusDot from "@/components/StatusDot";
import UsageBar from "@/components/UsageBar";
import { Button } from "@/components/ui/button";
import {
    Sheet,
    SheetContent,
    SheetDescription,
    SheetHeader,
    SheetTitle,
} from "@/components/ui/sheet";
import { useT } from "@/i18n";
import { hostHref } from "@/layout/nav";
import type { TopologyLink } from "@/lib/api";
import { fromNowPrecise, hostState } from "@/lib/time";

import { countBehind, type HostTree, linksOf, type TreeHost } from "./hostTree";
import type { Told } from "./past/words";
import { rateText, rttText, type Traffic } from "./quality";

interface Props {
    /** The project's slug. */
    slug: string;
    tree: HostTree;
    host: TreeHost | null;
    /** Unless its connection is quiet. */
    traffic?: Traffic;
    /** Why it is connected as it is. */
    why?: Told;
    onOpenLink: (link: TopologyLink) => void;
    onClose: () => void;
}

function Behind({ count }: { count: number }) {
    const t = useT();
    return count > 0 && <p className="px-2 text-text-secondary">{t("topology:machine.behind", { count })}</p>;
}

export default function MachineDetailPanel({ slug, tree, host, traffic, why, onOpenLink, onClose }: Props) {
    const t = useT();
    const machine = host?.machine;
    const sys = machine?.sys_info;
    const links = host ? linksOf(tree, host) : [];
    const live = machine?.sessions.length ?? 0;
    const { cpu, memory, disk, disk_mount } = machine?.usage ?? {};
    const bar = (label: string, percent: number | undefined, of?: string) => ({
        label,
        value: percent === undefined ? undefined : (
            <span className="flex items-center gap-2">
                <UsageBar value={percent} label={label} />
                <span className="truncate font-mono text-text-secondary">{of}</span>
            </span>
        ),
    });
    return (
        <Sheet open={!!host} onOpenChange={(open) => !open && onClose()}>
            <SheetContent className="w-[420px] sm:max-w-[420px] overflow-y-auto">
                {host && machine && (
                    <>
                        <SheetHeader>
                            <SheetTitle className="wrap-anywhere">{host.name}</SheetTitle>
                            <SheetDescription className="flex items-center gap-2">
                                <StatusDot tone={hostState(host.machine).tone} />
                                {hostState(host.machine).label}
                            </SheetDescription>
                        </SheetHeader>

                        <div className="space-y-6 px-4 pb-4 text-sm">
                            <Button size="sm" variant="outline" asChild>
                                <Link to={hostHref(slug, host.id)}>{t("topology:machine.open")}</Link>
                            </Button>

                            <section>
                                <h3 className="mb-2 font-medium">{t("topology:machine.links")}</h3>
                                <ul>
                                    {links.map(({ to, link }) => (
                                        <li key={`${link.a}|${link.b}`}>
                                            <Button variant="ghost" className="w-full justify-between px-2" onClick={() => onOpenLink(link)}>
                                                <span className="truncate">{to ?? (link.through_another ? t("topology:graph.another") : t("topology:graph.server"))}</span>
                                                <span className="flex shrink-0 items-center gap-2 text-text-secondary">
                                                    {[link.up ? t("topology:link.up") : t("topology:link.down"), rttText(link.rtt_ns)]
                                                        .filter(Boolean)
                                                        .join(" · ")}
                                                    <ChevronRight />
                                                </span>
                                            </Button>
                                        </li>
                                    ))}
                                </ul>
                                {why && (
                                    <div className="px-2 py-1 text-text-secondary">
                                        <p>{why.title}</p>
                                        {why.more.map((m) => (
                                            <p key={m} className="text-xs">
                                                {m}
                                            </p>
                                        ))}
                                    </div>
                                )}
                                <Behind count={countBehind(tree, host.id)} />
                                {links.length === 0 && <p className="text-text-secondary">{t("topology:machine.noLinks")}</p>}
                                {traffic && (
                                    <DataList
                                        items={[
                                            { label: t("topology:machine.toHost"), value: rateText(traffic.to_host) },
                                            { label: t("topology:machine.fromHost"), value: rateText(traffic.from_host) },
                                        ]}
                                    />
                                )}
                            </section>

                            <section>
                                <h3 className="mb-2 font-medium">{t("topology:machine.info")}</h3>
                                <DataList
                                    items={[
                                        { label: t("topology:machine.os"), value: <OsName host={{ ...sys, os: machine.os }} /> },
                                        { label: t("topology:machine.kernel"), value: sys?.kernel_version },
                                        {
                                            label: t("topology:machine.memory"),
                                            value: sys?.mem_total_bytes ? `${(sys.mem_total_bytes / 1024 ** 3).toFixed(1)} GiB` : undefined,
                                        },
                                        bar(t("topology:usage.cpu"), cpu),
                                        bar(t("topology:machine.memoryUsed"), memory),
                                        bar(t("topology:machine.disk"), disk, disk_mount),
                                        { label: t("topology:machine.sessions"), value: live },
                                        { label: t("topology:machine.lastSeen"), value: fromNowPrecise(machine.last_seen_at) },
                                    ]}
                                />
                            </section>
                        </div>
                    </>
                )}
            </SheetContent>
        </Sheet>
    );
}

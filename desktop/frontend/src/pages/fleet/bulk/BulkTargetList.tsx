import StatusDot from "@/components/StatusDot";
import { Badge } from "@/components/ui/badge";
import { Checkbox } from "@/components/ui/checkbox";
import type { Host } from "@/lib/api";
import { hostOnline } from "@/lib/time";

import { formatTag } from "../tags/hostTags";
import { hostName } from "@/lib/hostName";
import { useT } from "@/i18n";

// BulkTargetList previews the hosts a bulk action will go to: the
// filtered host list as it was when the dialog opened, one tickbox per
// host (all ticked at first). A host without an agent is listed but
// cannot be picked; an offline one can, and is reported as offline.
export default function BulkTargetList({
    hosts,
    selected,
    onChange,
    unfit = () => undefined,
    about,
}: {
    hosts: readonly Host[];
    /** Ticked host ids. */
    selected: ReadonlySet<string>;
    onChange: (next: Set<string>) => void;
    /** Why a host with an agent cannot be picked, if so. */
    unfit?: (host: Host) => string | undefined;
    /** What is said of a host, instead of its agent's version and its tags. */
    about?: (host: Host) => string | undefined;
}) {
    const t = useT();
    const selectable = hosts.filter((h) => h.agent_id && !unfit(h));
    const offline = hosts.filter((h) => h.agent_id && !hostOnline(h)).length;
    const noAgent = hosts.filter((h) => !h.agent_id).length;
    const lookOnly = hosts.filter((h) => h.agent_id && h.look_only && unfit(h)).length;
    const allTicked = selectable.length > 0 && selectable.every((h) => selected.has(h.id));

    const toggle = (id: string) => {
        const next = new Set(selected);
        if (next.has(id)) next.delete(id);
        else next.add(id);
        onChange(next);
    };

    return (
        <div data-testid="bulk-target-list" className="flex flex-col gap-1.5">
            <div className="flex items-center gap-2 border-x border-transparent px-2 text-xs text-text-secondary" data-testid="bulk-target-counts">
                <Checkbox
                    checked={allTicked}
                    disabled={selectable.length === 0}
                    onCheckedChange={() => onChange(new Set(allTicked ? [] : selectable.map((h) => h.id)))}
                    aria-label={allTicked ? t("hosts:bulk.targets.untickAll") : t("hosts:bulk.targets.tickAll")}
                />
                <span>
                    {t("hosts:bulk.targets.selected", { n: selected.size, count: hosts.length })}
                    {offline > 0 && ` · ${t("hosts:offline", { n: offline })}`}
                    {lookOnly > 0 && ` · ${t("common:lookOnly.count", { count: lookOnly })}`}
                    {noAgent > 0 && ` · ${t("hosts:bulk.targets.noAgents", { n: noAgent })}`}
                </span>
            </div>
            <ul className="max-h-64 overflow-auto rounded-md border border-border">
                {hosts.map((h) => {
                    const online = hostOnline(h);
                    const why = h.agent_id ? unfit(h) : t("hosts:bulk.targets.noAgent");
                    const pickable = !why;
                    return (
                        <li
                            key={h.id}
                            data-testid={`bulk-target-${h.id}`}
                            className="flex flex-wrap items-center gap-x-2 gap-y-1 border-b border-border px-2 py-1.5 text-sm last:border-b-0"
                        >
                            <Checkbox
                                checked={pickable && selected.has(h.id)}
                                disabled={!pickable}
                                onCheckedChange={() => toggle(h.id)}
                                aria-label={t("hosts:bulk.targets.include", { host: hostName(h) })}
                            />
                            <StatusDot tone={online ? "success" : "neutral"} title={online ? t("common:host.online") : t("common:host.offline")} />
                            <span className="font-medium text-text-primary">{hostName(h)}</span>
                            {!about && <span className="text-xs text-text-muted">{h.build_version || t("hosts:unknownBuild")}</span>}
                            {!pickable ? (
                                <span className="text-xs text-text-muted">{why}</span>
                            ) : (
                                !online && <span className="text-xs text-text-muted">{t("hosts:bulk.targets.offline")}</span>
                            )}
                            <span className="ml-auto flex flex-wrap justify-end gap-1">
                                {about && <span className="font-mono text-xs break-all text-text-secondary">{about(h)}</span>}
                                {(about ? [] : (h.tags ?? [])).map((tag) => (
                                    <Badge key={tag.key} className="font-mono">
                                        {formatTag(tag)}
                                    </Badge>
                                ))}
                            </span>
                        </li>
                    );
                })}
            </ul>
        </div>
    );
}

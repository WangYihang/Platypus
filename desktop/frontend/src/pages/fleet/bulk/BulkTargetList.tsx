import StatusDot from "@/components/StatusDot";
import { Badge } from "@/components/ui/badge";
import { Checkbox } from "@/components/ui/checkbox";
import type { Host } from "@/lib/api";
import { hostOnline } from "@/lib/time";

import { formatTag } from "../tags/hostTags";
import { hostLabel } from "./bulkTargets";

// BulkTargetList previews the hosts a bulk action will go to: the
// filtered host list as it was when the dialog opened, one tickbox per
// host (all ticked at first). A host without an agent is listed but
// cannot be picked; an offline one can, and is reported as offline.
export default function BulkTargetList({
    hosts,
    selected,
    onChange,
    offlineNote = "will be reported offline",
    disabled = false,
}: {
    hosts: readonly Host[];
    /** Ticked host ids. */
    selected: ReadonlySet<string>;
    onChange: (next: Set<string>) => void;
    offlineNote?: string;
    disabled?: boolean;
}) {
    const selectable = hosts.filter((h) => h.agent_id);
    const offline = hosts.filter((h) => h.agent_id && !hostOnline(h)).length;
    const noAgent = hosts.length - selectable.length;
    const allTicked = selectable.length > 0 && selectable.every((h) => selected.has(h.id));

    const toggle = (id: string) => {
        const next = new Set(selected);
        if (next.has(id)) next.delete(id);
        else next.add(id);
        onChange(next);
    };

    return (
        <div data-testid="bulk-target-list" className="flex flex-col gap-1.5">
            <div className="flex items-center gap-2 text-xs text-text-secondary" data-testid="bulk-target-counts">
                <Checkbox
                    checked={allTicked}
                    disabled={disabled || selectable.length === 0}
                    onCheckedChange={() => onChange(new Set(allTicked ? [] : selectable.map((h) => h.id)))}
                    aria-label={allTicked ? "Untick all hosts" : "Tick all hosts"}
                />
                <span>
                    {selected.size} of {hosts.length} host{hosts.length === 1 ? "" : "s"} selected
                    {offline > 0 && ` · ${offline} offline`}
                    {noAgent > 0 && ` · ${noAgent} without an agent`}
                </span>
            </div>
            <ul className="max-h-64 overflow-auto rounded-md border border-border">
                {hosts.map((h) => {
                    const online = hostOnline(h);
                    const pickable = !!h.agent_id;
                    return (
                        <li
                            key={h.id}
                            data-testid={`bulk-target-${h.id}`}
                            className="flex items-center gap-2 border-b border-border px-2 py-1.5 text-sm last:border-b-0"
                        >
                            <Checkbox
                                checked={pickable && selected.has(h.id)}
                                disabled={disabled || !pickable}
                                onCheckedChange={() => toggle(h.id)}
                                aria-label={`Include ${hostLabel(h)}`}
                            />
                            <StatusDot tone={online ? "success" : "neutral"} title={online ? "Online" : "Offline"} />
                            <span className="font-medium text-text-primary">{hostLabel(h)}</span>
                            <span className="text-xs text-text-muted">{h.build_version || "unknown build"}</span>
                            {!pickable ? (
                                <span className="text-xs text-text-muted">no agent: cannot be targeted</span>
                            ) : (
                                !online && <span className="text-xs text-warning">offline: {offlineNote}</span>
                            )}
                            <span className="ml-auto flex flex-wrap justify-end gap-1">
                                {(h.tags ?? []).map((t) => (
                                    <Badge key={t.key} className="font-mono">
                                        {formatTag(t)}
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

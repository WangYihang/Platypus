import { useId, useState } from "react";

import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { word, useT } from "@/i18n";
import type { AccessLevel } from "@/lib/api";

import { type Choice, choices, chosen, given, toggled, withRow } from "./levels";
import PermissionBox from "./PermissionBox";

interface Props {
    level: AccessLevel;
    permissions: readonly string[];
    held: ReadonlySet<string>;
    describe: (permission: string) => string;
    onChange: (permissions: string[]) => void;
}

const LABELS = { none: "access:none", view: "access:viewOnly", change: "access:change", custom: "access:custom" } as const;

// LevelRow is one kind of thing: not at all, view, change, or permissions
// ticked one by one.
export default function LevelRow({ level, permissions, held, describe, onChange }: Props) {
    const t = useT();
    const id = useId();
    const [open, setOpen] = useState(false);
    const now = chosen(level, permissions, held);
    const shown: Choice = open ? "custom" : now;
    const all = [...level.view, ...level.change];
    const on = all.filter((p) => permissions.includes(p));

    function choose(next: Choice) {
        setOpen(next === "custom");
        if (next === "custom") return;
        onChange(withRow(level, permissions, next === "none" ? [] : given(level, next, held)));
    }

    return (
        <div className="border-t border-border py-3 first:border-t-0 first:pt-0 last:pb-0">
            <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
                <div className="min-w-0 flex-1 basis-60">
                    <div id={id} className="text-sm font-medium">
                        {word("access:kind", level.kind)}
                    </div>
                    <div className="text-xs text-text-secondary">{word("access:about", level.kind, "")}</div>
                    {on.length > 0 && (
                        <div className="mt-0.5 font-mono text-xs break-words text-text-muted">{on.join(" ")}</div>
                    )}
                </div>
                <ToggleGroup
                    type="single"
                    variant="outline"
                    size="sm"
                    aria-labelledby={id}
                    value={shown}
                    onValueChange={(v) => v && choose(v as Choice)}
                >
                    <ToggleGroupItem value="none">{t(LABELS.none)}</ToggleGroupItem>
                    {choices(level, held).map(({ choice, possible }) => (
                        <ToggleGroupItem key={choice} value={choice} disabled={!possible && shown !== choice}>
                            {t(LABELS[choice])}
                        </ToggleGroupItem>
                    ))}
                    {(all.length > 1 || shown === "custom") && (
                        <ToggleGroupItem value="custom">{t(LABELS.custom)}</ToggleGroupItem>
                    )}
                </ToggleGroup>
            </div>
            {shown === "custom" && (
                <div role="group" aria-labelledby={id} className="mt-2 pl-4">
                    {all.map((p) => (
                        <PermissionBox
                            key={p}
                            permission={p}
                            what={describe(p)}
                            checked={permissions.includes(p)}
                            held={held.has(p)}
                            onChange={(checked) => {
                                setOpen(true);
                                onChange(toggled(permissions, p, checked));
                            }}
                        />
                    ))}
                </div>
            )}
        </div>
    );
}

import type { HostTag } from "@/lib/api";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";

import { formatTag } from "./hostTags";
import { useT } from "@/i18n";

const SHOWN = 2;

// HostTagChips shows a host's first tags, those the list is filtered by
// before the others. Clicking one filters the list by it, or stops that.
// Tags are user content and render as plain text.
export default function HostTagChips({
    tags = [],
    active,
    onToggle,
}: {
    tags?: HostTag[];
    active: readonly string[];
    onToggle: (tag: string) => void;
}) {
    const t = useT();
    if (tags.length === 0) return null;
    const all = tags.map(formatTag);
    const ordered = [...all.filter((tag) => active.includes(tag)), ...all.filter((tag) => !active.includes(tag))];
    const rest = ordered.slice(SHOWN);
    return (
        <span data-testid="host-tag-chips" className="flex min-w-0 items-center gap-1">
            {ordered.slice(0, SHOWN).map((tag) => {
                const on = active.includes(tag);
                return (
                    <Button
                        key={tag}
                        variant="ghost"
                        size="xs"
                        aria-pressed={on}
                        title={on ? t("hosts:tags.unfilter", { tag }) : t("hosts:tags.filter", { tag })}
                        className="min-w-0 shrink rounded-sm p-0"
                        onClick={() => onToggle(tag)}
                    >
                        <Badge
                            className={
                                on
                                    ? "shrink border-text-secondary font-mono font-normal text-text-primary"
                                    : "shrink font-mono font-normal"
                            }
                        >
                            <span className="max-w-40 truncate">{tag}</span>
                        </Badge>
                    </Button>
                );
            })}
            {rest.length > 0 && (
                <span className="pl-1 text-xs text-text-secondary" title={rest.join("\n")}>
                    +{rest.length}
                </span>
            )}
        </span>
    );
}

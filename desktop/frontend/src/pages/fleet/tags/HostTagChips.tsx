import type { HostTag } from "@/lib/api";
import { Badge } from "@/components/ui/badge";

import { formatTag } from "./hostTags";

// HostTagChips shows a host's tags as small chips. Clicking one
// toggles it as a host-list filter; the click does not reach the row
// or card underneath (which would open the host). Tags are user
// content and render as plain text.
export default function HostTagChips({
    tags,
    active,
    onToggle,
}: {
    tags?: HostTag[];
    active: readonly string[];
    onToggle: (tag: string) => void;
}) {
    if (!tags || tags.length === 0) return null;
    return (
        <span data-testid="host-tag-chips" className="flex flex-wrap gap-1">
            {tags.map((t) => {
                const tag = formatTag(t);
                const on = active.includes(tag);
                return (
                    <Badge key={t.key} asChild variant={on ? "default" : "outline"}>
                        <button
                            type="button"
                            aria-pressed={on}
                            title={on ? `Stop filtering by ${tag}` : `Show only hosts tagged ${tag}`}
                            className="cursor-pointer font-mono text-[11px]"
                            onClick={(e) => {
                                e.stopPropagation();
                                onToggle(tag);
                            }}
                        >
                            {tag}
                        </button>
                    </Badge>
                );
            })}
        </span>
    );
}

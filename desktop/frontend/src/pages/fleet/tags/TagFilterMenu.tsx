import { Tag, X } from "lucide-react";

import { Button } from "@/components/ui/button";
import {
    DropdownMenu,
    DropdownMenuCheckboxItem,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuLabel,
    DropdownMenuSeparator,
    DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";

// TagFilterMenu is the host list's tag filter: a menu of the tags in
// use (ticking several keeps hosts carrying all of them) and the
// active filters as removable chips.
export default function TagFilterMenu({
    options,
    active,
    onToggle,
    onClear,
}: {
    options: readonly string[];
    active: readonly string[];
    onToggle: (tag: string) => void;
    onClear: () => void;
}) {
    // A filter from a link may name a tag no host carries any more;
    // list it so it can still be unticked.
    const all = [...new Set([...options, ...active])].sort((a, b) => a.localeCompare(b));
    return (
        <div className="flex flex-wrap items-center gap-1.5" data-testid="host-tag-filter">
            <DropdownMenu>
                <DropdownMenuTrigger asChild>
                    <Button variant="outline" size="sm" disabled={all.length === 0}>
                        <Tag className="size-3.5" />
                        Tags{active.length > 0 ? ` (${active.length})` : ""}
                    </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="start" className="max-h-80 overflow-auto">
                    <DropdownMenuLabel className="text-xs">Hosts with all of</DropdownMenuLabel>
                    {all.map((tag) => (
                        <DropdownMenuCheckboxItem
                            key={tag}
                            checked={active.includes(tag)}
                            onCheckedChange={() => onToggle(tag)}
                            onSelect={(e) => e.preventDefault()}
                            className="font-mono text-xs"
                        >
                            {tag}
                        </DropdownMenuCheckboxItem>
                    ))}
                    {active.length > 0 && (
                        <>
                            <DropdownMenuSeparator />
                            <DropdownMenuItem onSelect={onClear} className="text-xs">
                                Clear tag filters
                            </DropdownMenuItem>
                        </>
                    )}
                </DropdownMenuContent>
            </DropdownMenu>
            {active.map((tag) => (
                <Button
                    key={tag}
                    variant="secondary"
                    size="xs"
                    className="font-mono"
                    aria-label={`Remove tag filter ${tag}`}
                    onClick={() => onToggle(tag)}
                >
                    {tag}
                    <X />
                </Button>
            ))}
        </div>
    );
}

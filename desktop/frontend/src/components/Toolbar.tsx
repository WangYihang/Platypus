import { Search } from "lucide-react";
import type { ReactNode } from "react";

import RefreshButton from "@/components/RefreshButton";
import { Input } from "@/components/ui/input";
import { cn } from "@/lib/cn";

interface Props {
    /** Before the search box: what decides the kind of list below. */
    leading?: ReactNode;
    search?: { value: string; onChange: (next: string) => void; placeholder?: string };
    /** Filters and whatever else belongs on the left, after the search box. */
    children?: ReactNode;
    /** How many there are, before the buttons on the right. */
    count?: ReactNode;
    onRefresh?: () => unknown;
    refreshing?: boolean;
    refreshLabel?: string;
    /** Buttons on the right, after refresh. */
    actions?: ReactNode;
}

// Toolbar is the row above a list: search and filters on the left; count,
// refresh and actions on the right.
export default function Toolbar({ leading, search, children, count, onRefresh, refreshing, refreshLabel, actions }: Props) {
    const placeholder = search?.placeholder ?? "Search…";
    return (
        <div className="flex flex-wrap items-center gap-2 max-md:items-start">
            <div className={cn("flex min-w-0 grow flex-wrap items-center gap-2", search && "max-md:basis-60")}>
                {leading}
                {search && (
                    <div className="relative min-w-40 flex-1 md:w-70 md:flex-none">
                        <Search className="pointer-events-none absolute top-1/2 left-3 size-3.5 -translate-y-1/2 text-text-muted" />
                        <Input
                            type="search"
                            aria-label={placeholder}
                            placeholder={placeholder}
                            value={search.value}
                            onChange={(e) => search.onChange(e.target.value)}
                            className="h-8 pl-8"
                        />
                    </div>
                )}
                {children}
            </div>
            <div className="flex flex-wrap items-center gap-2 empty:hidden">
                {count && <span className="mr-2 text-sm text-text-secondary tabular-nums">{count}</span>}
                {onRefresh && (
                    <RefreshButton shrinks loading={refreshing} aria-label={refreshLabel} onClick={() => void onRefresh()} />
                )}
                {actions}
            </div>
        </div>
    );
}

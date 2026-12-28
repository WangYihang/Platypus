import { Search } from "lucide-react";
import type { CSSProperties, ReactNode } from "react";

import { Input } from "@/components/ui/input";
import { cn } from "@/lib/cn";
import { useT } from "@/i18n";

interface Props {
    /** Before the search box: what decides the kind of list below. */
    leading?: ReactNode;
    search?: { value: string; onChange: (next: string) => void; placeholder?: string };
    /** Filters and whatever else belongs on the left, after the search box. */
    children?: ReactNode;
    /** How many there are, before the buttons on the right. */
    count?: ReactNode;
    /** Buttons on the right. */
    actions?: ReactNode;
}

/** Room for all of the placeholder, in the width of digits: a Latin letter takes
 *  0.78 on average, a Chinese one 1.6. The icon and the clear button take 6rem. */
function widthFor(placeholder: string) {
    const chinese = placeholder.match(/[\u3000-\u9fff]/g)?.length ?? 0;
    return `max(17.5rem, ${Math.ceil((placeholder.length - chinese) * 0.78 + chinese * 1.6)}ch + 6rem)`;
}

// Toolbar is the row above a list: search and filters on the left; count,
// and actions on the right.
export default function Toolbar({ leading, search, children, count, actions }: Props) {
    const t = useT();
    const placeholder = search?.placeholder ?? t("common:search");
    return (
        <div className="flex flex-wrap items-center gap-2 max-md:items-start">
            <div className={cn("flex min-w-0 grow flex-wrap items-center gap-2", search && "max-md:basis-60")}>
                {leading}
                {search && (
                    <div className="relative min-w-40 flex-1 text-sm md:w-(--search) md:max-w-full md:flex-none" style={{ "--search": widthFor(placeholder) } as CSSProperties}>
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
                {actions}
            </div>
        </div>
    );
}

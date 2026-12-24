import { Command as Cmdk, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "cmdk";
import { Check, Search } from "lucide-react";
import { type ReactNode, useMemo, useRef, useState } from "react";

import { type Command, rankCommands } from "./commandRank";
import { useT } from "@/i18n";

// More than this is not read, it is searched.
const MAX_SHOWN = 50;
const MAX_PER_GROUP = 8;

interface Props {
    label: string;
    placeholder: string;
    commands: readonly Command[];
    // Found in another way, and shown last under their group.
    below?: readonly Command[];
    // There are more commands than these, which onQuery brings.
    more?: boolean;
    // Called with what is typed, for commands that depend on it.
    onQuery?: (query: string) => void;
    onRun: (c: Command) => void;
    footer?: ReactNode;
}

// CommandMenu is a searchable list: the command palette, and the project
// and host switchers. Without a search it shows the start of each group;
// with one, the matches, the best first and selected.
export default function CommandMenu({ label, placeholder, commands, below, more, onQuery, onRun, footer }: Props) {
    const t = useT();
    const [query, setQuery] = useState("");
    const [selected, setSelected] = useState("");
    const list = useRef<HTMLDivElement>(null);

    const matches = useMemo(() => rankCommands(commands, query), [commands, query]);
    const searching = query.trim() !== "";
    const groups = useMemo(() => {
        if (searching) return [{ name: "", items: matches.slice(0, MAX_SHOWN) }, { name: below?.[0]?.group ?? "", items: below ?? [] }];
        const byName = new Map<string, Command[]>();
        for (const c of matches) byName.set(c.group, [...(byName.get(c.group) ?? []), c]);
        return [...byName].map(([name, items]) => ({ name, items: items.slice(0, MAX_PER_GROUP) }));
    }, [matches, below, searching]);
    const shown = groups.flatMap((g) => g.items);
    const hidden = matches.length + (searching ? (below?.length ?? 0) : 0) - shown.length;

    return (
        <Cmdk
            label={label}
            shouldFilter={false}
            loop
            value={shown.some((c) => c.id === selected) ? selected : (shown[0]?.id ?? "")}
            onValueChange={setSelected}
            className="flex min-h-0 flex-col text-sm"
        >
            <div className="flex items-center gap-2 border-b border-border px-3">
                <Search aria-hidden className="size-4 shrink-0 text-text-muted" />
                <CommandInput
                    autoFocus
                    value={query}
                    onValueChange={(q) => {
                        setQuery(q);
                        setSelected("");
                        onQuery?.(q);
                        list.current?.scrollTo({ top: 0 });
                    }}
                    placeholder={placeholder}
                    className="h-11 min-w-0 flex-1 bg-transparent outline-none placeholder:text-text-muted"
                />
            </div>
            <CommandList ref={list} label={t("layout:palette.suggestions")} className="max-h-90 overflow-y-auto p-1">
                <CommandEmpty className="p-6 text-center text-text-muted">{t("layout:palette.noMatches")}</CommandEmpty>
                {groups.filter((g) => g.items.length > 0).map((g) => (
                    <CommandGroup key={g.name} heading={g.name || undefined}>
                        {g.items.map((c) => (
                            <CommandItem
                                key={c.id}
                                value={c.id}
                                onSelect={() => onRun(c)}
                                className="flex min-h-8 cursor-pointer items-center gap-3 rounded-sm px-2 py-1.5 data-[selected=true]:bg-surface-hover"
                            >
                                {c.icon}
                                <span className="min-w-0 flex-1 truncate">{c.label}</span>
                                {c.hint && <span className="shrink-0 truncate text-xs text-text-muted">{c.hint}</span>}
                                {c.current && <Check aria-label={t("layout:palette.current")} className="size-3.5 shrink-0" />}
                            </CommandItem>
                        ))}
                    </CommandGroup>
                ))}
                {(hidden > 0 || more) && (
                    <p className="px-2 py-1.5 text-xs text-text-muted">
                        {more ? t("layout:palette.more") : t("layout:palette.moreCounted", { n: hidden })}
                    </p>
                )}
            </CommandList>
            {footer && <div className="border-t border-border p-1">{footer}</div>}
        </Cmdk>
    );
}

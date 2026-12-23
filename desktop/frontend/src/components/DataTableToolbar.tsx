import { ChevronDown, Columns3, ListFilter, Menu, Plus, Rows4, X } from "lucide-react";
import { type ComponentProps, type ReactNode, useState } from "react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";

import CheckboxLabel from "@/components/CheckboxLabel";
import type { FilterOption, TableFilter } from "@/components/DataTable";
import InlineError from "@/components/InlineError";
import OptionSelect from "@/components/OptionSelect";
import Toolbar from "@/components/Toolbar";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
    DropdownMenu,
    DropdownMenuCheckboxItem,
    DropdownMenuContent,
    DropdownMenuGroup,
    DropdownMenuLabel,
    DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { cn } from "@/lib/cn";
import { spaced } from "@/lib/nouns";
import { usePreference } from "@/lib/preferences";
import { useDebouncedValue } from "@/lib/useDebouncedValue";
import { type TableState, toggled } from "@/lib/useTableState";
import { useT } from "@/i18n";

interface ToolbarColumn {
    id: string;
    header: string;
    primary?: boolean;
    actions?: boolean;
    sort?: unknown;
}

interface Visibility {
    shown: Record<string, boolean>;
    show: (id: string, visible: boolean) => void;
}

interface Props {
    id: string;
    state: TableState;
    phone: boolean;
    /** The columns and the row height are not worth a choice. */
    fixed: boolean;
    leading?: ReactNode;
    search?: string;
    columns: readonly ToolbarColumn[];
    visibility: Visibility;
    filters: readonly TableFilter[];
    count: string | null;
    children?: ReactNode;
}

// DataTableToolbar is DataTable's own Toolbar: search, a menu per filter,
// the chosen filters as chips below, and the columns and row height on
// the right. On a phone order and filters open below the search box.
export default function DataTableToolbar(props: Props) {
    const t = useT();
    const { state, phone, filters, count, children } = props;
    const [open, setOpen] = useState(false);
    const on = filters.reduce((n, f) => n + onOf(state, f).length, 0);
    return (
        <>
            <Toolbar
                leading={props.leading}
                search={props.search ? { value: state.text, onChange: state.setText, placeholder: props.search } : undefined}
                count={!phone && count}
                actions={!phone && !props.fixed && <ViewControls columns={props.columns} visibility={props.visibility} />}
            >
                {phone && (filters.length > 0 || props.columns.some((c) => c.sort)) && (
                    <Button
                        size="sm"
                        variant="outline"
                        aria-expanded={open}
                        aria-controls={`${props.id}-filters`}
                        onClick={() => setOpen(!open)}
                    >
                        <ListFilter />
                        {t("common:table.filters")}
                        {on > 0 && <Badge className="rounded-full">{on}</Badge>}
                    </Button>
                )}
                {!phone && <FilterMenus filters={filters} state={state} />}
                {children}
            </Toolbar>
            {phone && open && <PhoneFilters {...props} />}
            {on > 0 && <Chips filters={filters} state={state} />}
            {phone && count && <span className="text-sm text-text-secondary tabular-nums">{count}</span>}
        </>
    );
}

// optionsOf adds to a filter's options the values that are on but not
// among them, such as a tag from a link that no row has any more.
function optionsOf({ options = [], text, find }: TableFilter, on: readonly string[]): FilterOption[] {
    const known = new Set(options.map((o) => o.value));
    const count = text || find ? undefined : 0;
    return [...options, ...on.filter((value) => !known.has(value)).map((value) => ({ value, count }))];
}

const onOf = (state: TableState, { id }: TableFilter): readonly string[] => state.filters[id] ?? [];

// choose is what is on after value was clicked.
function choose({ single }: TableFilter, on: readonly string[], value: string) {
    return toggled(single && !on.includes(value) ? [] : on, value);
}

interface FilterProps {
    filter: TableFilter;
    on: readonly string[];
    set: (values: readonly string[]) => void;
}

const typed = (f: TableFilter) => !!(f.text || f.find);

function FilterMenus({ filters, state }: { filters: readonly TableFilter[]; state: TableState }) {
    const t = useT();
    const more = filters.filter((f) => f.more);
    return (
        <>
            {filters
                .filter((f) => !f.more)
                .map((f) => (
                    <FilterMenu key={f.id} filter={f} on={onOf(state, f)} set={(v) => state.setFilter(f.id, v)} />
                ))}
            {more.length > 0 && (
                <ButtonMenu
                    className="border-dashed font-normal text-text-secondary"
                    trigger={
                        <>
                            <Plus />
                            {t("common:table.addFilter")}
                        </>
                    }
                >
                    {more.map((f) => (
                        <DropdownMenuGroup key={f.id} aria-label={f.label}>
                            <DropdownMenuLabel className="text-xs text-text-secondary">{f.label}</DropdownMenuLabel>
                            <FilterItems filter={f} on={onOf(state, f)} set={(v) => state.setFilter(f.id, v)} />
                        </DropdownMenuGroup>
                    ))}
                </ButtonMenu>
            )}
        </>
    );
}

// FilterMenu is one filter's button with its menu.
export function FilterMenu({ filter, on, set }: FilterProps) {
    const n = on.length;
    const button = {
        className: cn(n > 0 && "border-border-strong bg-accent dark:bg-accent"),
        children: (
            <>
                {filter.label}
                {n > 0 && !filter.single && ` (${n})`}
                <ChevronDown className="text-text-muted" />
            </>
        ),
    };
    if (!typed(filter)) {
        return (
            <ButtonMenu className={button.className} trigger={button.children}>
                <FilterItems filter={filter} on={on} set={set} />
            </ButtonMenu>
        );
    }
    // Not a menu: those take typing for a jump to an item.
    return (
        <Popover>
            <PopoverTrigger asChild>
                <Button size="sm" variant="outline" {...button} />
            </PopoverTrigger>
            <PopoverContent align="start" aria-label={filter.label} className="p-3">
                <TypedFilter filter={filter} on={on} set={set} />
            </PopoverContent>
        </Popover>
    );
}

// TypedFilter is a box to type a value in, or to look values up with,
// above the values to click.
function TypedFilter({ filter, on, set }: FilterProps) {
    const t = useT();
    const { find, text: placeholder, label } = filter;
    const [text, setText] = useState("");
    const q = useDebouncedValue(text.trim(), 250);
    const found = useQuery({
        ...(find?.(q) ?? { queryKey: ["no filter values"], queryFn: () => [] }),
        enabled: !!find,
        placeholderData: keepPreviousData,
    });
    const options = optionsOf(filter, on);
    const known = new Set(options.map((o) => o.value));
    const rest = (found.data ?? []).filter((o) => !known.has(o.value));
    const name = placeholder ?? t("common:table.find", { what: spaced(label.toLowerCase()) });
    return (
        <div className="grid gap-3">
            <Input
                aria-label={name}
                placeholder={name}
                className="h-8"
                value={text}
                onChange={(e) => setText(e.target.value)}
                onKeyDown={(e) => {
                    const value = text.trim();
                    if (e.key !== "Enter" || find || !value) return;
                    e.preventDefault();
                    if (!on.includes(value)) set(choose(filter, on, value));
                    setText("");
                }}
            />
            {!find && <p className="text-xs text-text-muted">{t("common:table.enterToFilter")}</p>}
            <div className="grid max-h-64 gap-2 overflow-y-auto empty:hidden">
                {[...options, ...rest].map((o) => (
                    <FilterBox key={o.value} option={o} filter={filter} on={on} set={set} />
                ))}
            </div>
            <InlineError error={found.error} onRetry={() => void found.refetch()} />
            {find && q && found.data?.length === 0 && <p className="text-xs text-text-muted">{t("common:table.nothingFound")}</p>}
        </div>
    );
}

function FilterBox({ option: o, filter, on, set }: FilterProps & { option: FilterOption }) {
    return (
        <CheckboxLabel checked={on.includes(o.value)} onChange={() => set(choose(filter, on, o.value))}>
            <span className={cn("min-w-0 truncate text-text-primary", filter.mono && "font-mono text-xs")}>
                {o.label ?? o.value}
            </span>
        </CheckboxLabel>
    );
}

function ButtonMenu({
    trigger,
    children,
    align = "start",
    ...button
}: { trigger: ReactNode; align?: "start" | "end" } & ComponentProps<typeof Button>) {
    return (
        <DropdownMenu>
            <DropdownMenuTrigger asChild>
                <Button size="sm" variant="outline" {...button}>
                    {trigger}
                </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align={align} className="max-h-96 min-w-48">
                {children}
            </DropdownMenuContent>
        </DropdownMenu>
    );
}

// keepOpen lets several boxes of a menu be ticked in one go.
const keepOpen = (e: Event) => e.preventDefault();

function FilterItems({ filter, on, set }: FilterProps) {
    const t = useT();
    const options = optionsOf(filter, on);
    if (options.length === 0) return <div className="px-2 py-1.5 text-xs text-text-muted">{t("common:nothingToChoose")}</div>;
    return options.map((o) => (
        <DropdownMenuCheckboxItem
            key={o.value}
            checked={on.includes(o.value)}
            onSelect={keepOpen}
            onCheckedChange={() => set(choose(filter, on, o.value))}
        >
            <span className={cn(filter.mono && "font-mono text-xs")}>{o.label ?? o.value}</span>
            {o.count !== undefined && <span className="ml-auto pl-4 text-xs text-text-muted tabular-nums">{o.count}</span>}
        </DropdownMenuCheckboxItem>
    ));
}

function Chips({ filters, state }: { filters: readonly TableFilter[]; state: TableState }) {
    const t = useT();
    return (
        <ul aria-label={t("common:table.activeFilters")} className="flex flex-wrap items-center gap-2">
            {filters.flatMap((f) =>
                optionsOf(f, onOf(state, f))
                    .filter((o) => onOf(state, f).includes(o.value))
                    .map((o) => {
                        const label = o.label ?? o.value;
                        return (
                            <li key={`${f.id} ${o.value}`} className="max-w-full">
                                <Badge className="h-7 gap-1.5 rounded-md pr-0.5 pl-2.5 text-sm font-normal">
                                    {f.chip ?? f.label}
                                    <span className={cn("truncate text-text-primary", f.mono && "font-mono")}>{label}</span>
                                    <Button
                                        size="icon-xs"
                                        variant="ghost"
                                        aria-label={t("common:table.removeFilter", { filter: f.chip ?? f.label, value: label })}
                                        onClick={() => state.toggleFilter(f.id, o.value)}
                                    >
                                        <X />
                                    </Button>
                                </Badge>
                            </li>
                        );
                    }),
            )}
            <li>
                <Button size="xs" variant="ghost" className="text-sm font-normal text-text-secondary" onClick={state.clear}>
                    {t("common:table.clearAll")}
                </Button>
            </li>
        </ul>
    );
}

function ViewControls({ columns, visibility }: Pick<Props, "columns" | "visibility">) {
    const t = useT();
    const [density, setDensity] = usePreference("ui.density");
    const dense = density === "compact";
    const label = dense ? t("common:table.taller") : t("common:table.shorter");
    return (
        <>
            <ButtonMenu
                align="end"
                trigger={
                    <>
                        <Columns3 />
                        {t("common:table.columns")}
                    </>
                }
            >
                {columns
                    .filter((c) => !c.primary && !c.actions)
                    .map((c) => (
                        <DropdownMenuCheckboxItem
                            key={c.id}
                            checked={visibility.shown[c.id]}
                            onSelect={keepOpen}
                            onCheckedChange={(v) => visibility.show(c.id, v === true)}
                        >
                            {c.header}
                        </DropdownMenuCheckboxItem>
                    ))}
            </ButtonMenu>
            <Button
                size="icon-sm"
                variant="outline"
                aria-label={label}
                title={label}
                onClick={() => setDensity(dense ? "comfortable" : "compact")}
            >
                {dense ? <Menu /> : <Rows4 />}
            </Button>
        </>
    );
}

function PhoneFilters({ id, state, columns, filters }: Props) {
    const t = useT();
    const sort = state.sort;
    const sortable = columns.filter((c) => c.sort);
    return (
        <div id={`${id}-filters`} className="grid gap-4 rounded-lg border border-border p-4">
            {sortable.length > 0 && (
                <div className="flex items-center gap-3 text-sm text-text-secondary">
                    {t("common:table.sortBy")}
                    <OptionSelect
                        aria-label={t("common:table.sortBy")}
                        size="sm"
                        className="min-w-0 flex-1"
                        value={sort?.id ?? ""}
                        placeholder={t("common:table.defaultOrder")}
                        onChange={(to) => state.setSort({ id: to, desc: false })}
                        options={sortable.map((c) => ({ value: c.id, label: c.header }))}
                    />
                    <Button
                        size="sm"
                        variant="outline"
                        disabled={!sort}
                        onClick={() => sort && state.setSort({ id: sort.id, desc: !sort.desc })}
                    >
                        {sort?.desc ? t("common:table.descending") : t("common:table.ascending")}
                    </Button>
                </div>
            )}
            {filters.map((f) => {
                const on = onOf(state, f);
                const set = (values: readonly string[]) => state.setFilter(f.id, values);
                const options = optionsOf(f, on);
                if (options.length === 0 && !typed(f)) return null;
                return (
                    <fieldset key={f.id} className="min-w-0">
                        <legend className="mb-2 text-xs text-text-secondary">{f.label}</legend>
                        {typed(f) ? (
                            <TypedFilter filter={f} on={on} set={set} />
                        ) : (
                            <div className="grid grid-cols-2 gap-2">
                                {options.map((o) => (
                                    <FilterBox key={o.value} option={o} filter={f} on={on} set={set} />
                                ))}
                            </div>
                        )}
                    </fieldset>
                );
            })}
        </div>
    );
}

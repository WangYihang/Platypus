import { ChevronDown, Columns3, ListFilter, Menu, Plus, Rows4, X } from "lucide-react";
import { type ComponentProps, type ReactNode, useState } from "react";

import CheckboxLabel from "@/components/CheckboxLabel";
import type { TableFilter } from "@/components/DataTable";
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
import { cn } from "@/lib/cn";
import { usePreference } from "@/lib/preferences";
import type { TableState } from "@/lib/useTableState";

interface ToolbarColumn {
    id: string;
    header: string;
    primary?: boolean;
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
    search?: string;
    columns: readonly ToolbarColumn[];
    visibility: Visibility;
    filters: readonly TableFilter[];
    count: string | null;
    onRefresh?: () => unknown;
    refreshing?: boolean;
    children?: ReactNode;
}

// DataTableToolbar is DataTable's own Toolbar: search, a menu per filter,
// the chosen filters as chips below, and the columns and row height on
// the right. On a phone order and filters open below the search box.
export default function DataTableToolbar(props: Props) {
    const { state, phone, filters, count, children } = props;
    const [open, setOpen] = useState(false);
    const on = filters.reduce((n, f) => n + state.filters[f.id].length, 0);
    return (
        <>
            <Toolbar
                search={props.search ? { value: state.text, onChange: state.setText, placeholder: props.search } : undefined}
                count={!phone && count}
                onRefresh={props.onRefresh}
                refreshing={props.refreshing}
                actions={!phone && <ViewControls columns={props.columns} visibility={props.visibility} />}
            >
                {phone ? (
                    <Button
                        size="sm"
                        variant="outline"
                        aria-expanded={open}
                        aria-controls={`${props.id}-filters`}
                        onClick={() => setOpen(!open)}
                    >
                        <ListFilter />
                        Filters
                        {on > 0 && <Badge className="rounded-full">{on}</Badge>}
                    </Button>
                ) : (
                    <FilterMenus filters={filters} state={state} />
                )}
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
function optionsOf(f: TableFilter, state: TableState) {
    const known = new Set(f.options.map((o) => o.value));
    return [...f.options, ...state.filters[f.id].filter((value) => !known.has(value)).map((value) => ({ value, count: 0, label: undefined }))];
}

function FilterMenus({ filters, state }: { filters: readonly TableFilter[]; state: TableState }) {
    const more = filters.filter((f) => f.more);
    return (
        <>
            {filters
                .filter((f) => !f.more)
                .map((f) => {
                    const on = state.filters[f.id].length;
                    return (
                        <ButtonMenu
                            key={f.id}
                            className={cn(on > 0 && "border-border-strong bg-accent dark:bg-accent")}
                            trigger={
                                <>
                                    {f.label}
                                    {on > 0 && ` (${on})`}
                                    <ChevronDown className="text-text-muted" />
                                </>
                            }
                        >
                            <FilterItems filter={f} state={state} />
                        </ButtonMenu>
                    );
                })}
            {more.length > 0 && (
                <ButtonMenu
                    className="border-dashed font-normal text-text-secondary"
                    trigger={
                        <>
                            <Plus />
                            Filter
                        </>
                    }
                >
                    {more.map((f) => (
                        <DropdownMenuGroup key={f.id} aria-label={f.label}>
                            <DropdownMenuLabel className="text-xs text-text-secondary">{f.label}</DropdownMenuLabel>
                            <FilterItems filter={f} state={state} />
                        </DropdownMenuGroup>
                    ))}
                </ButtonMenu>
            )}
        </>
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

function FilterItems({ filter, state }: { filter: TableFilter; state: TableState }) {
    const options = optionsOf(filter, state);
    if (options.length === 0) return <div className="px-2 py-1.5 text-xs text-text-muted">Nothing to choose from</div>;
    return options.map((o) => (
        <DropdownMenuCheckboxItem
            key={o.value}
            checked={state.filters[filter.id].includes(o.value)}
            onSelect={keepOpen}
            onCheckedChange={() => state.toggleFilter(filter.id, o.value)}
        >
            <span className={cn(filter.mono && "font-mono text-xs")}>{o.label ?? o.value}</span>
            {o.count !== undefined && <span className="ml-auto pl-4 text-xs text-text-muted tabular-nums">{o.count}</span>}
        </DropdownMenuCheckboxItem>
    ));
}

function Chips({ filters, state }: { filters: readonly TableFilter[]; state: TableState }) {
    return (
        <ul aria-label="Active filters" className="flex flex-wrap items-center gap-2">
            {filters.flatMap((f) =>
                optionsOf(f, state)
                    .filter((o) => state.filters[f.id].includes(o.value))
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
                                        aria-label={`Remove filter ${f.chip ?? f.label} ${label}`}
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
                    Clear all
                </Button>
            </li>
        </ul>
    );
}

function ViewControls({ columns, visibility }: Pick<Props, "columns" | "visibility">) {
    const [density, setDensity] = usePreference("ui.density");
    const dense = density === "compact";
    const label = dense ? "Taller rows" : "Shorter rows";
    return (
        <>
            <ButtonMenu
                align="end"
                trigger={
                    <>
                        <Columns3 />
                        Columns
                    </>
                }
            >
                {columns
                    .filter((c) => !c.primary)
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
    const sort = state.sort;
    const sortable = columns.filter((c) => c.sort);
    return (
        <div id={`${id}-filters`} className="grid gap-4 rounded-lg border border-border p-4">
            {sortable.length > 0 && (
                <div className="flex items-center gap-3 text-sm text-text-secondary">
                    Sort by
                    <OptionSelect
                        aria-label="Sort by"
                        size="sm"
                        className="min-w-0 flex-1"
                        value={sort?.id ?? ""}
                        placeholder="Default order"
                        onChange={(to) => state.setSort({ id: to, desc: false })}
                        options={sortable.map((c) => ({ value: c.id, label: c.header }))}
                    />
                    <Button
                        size="sm"
                        variant="outline"
                        disabled={!sort}
                        onClick={() => sort && state.setSort({ id: sort.id, desc: !sort.desc })}
                    >
                        {sort?.desc ? "Descending" : "Ascending"}
                    </Button>
                </div>
            )}
            {filters.map((f) => {
                const options = optionsOf(f, state);
                if (options.length === 0) return null;
                return (
                    <fieldset key={f.id} className="min-w-0">
                        <legend className="mb-2 text-xs text-text-secondary">{f.label}</legend>
                        <div className="grid grid-cols-2 gap-2">
                            {options.map((o) => (
                                <CheckboxLabel
                                    key={o.value}
                                    checked={state.filters[f.id].includes(o.value)}
                                    onChange={() => state.toggleFilter(f.id, o.value)}
                                >
                                    <span className={cn("min-w-0 truncate text-text-primary", f.mono && "font-mono text-xs")}>
                                        {o.label ?? o.value}
                                    </span>
                                </CheckboxLabel>
                            ))}
                        </div>
                    </fieldset>
                );
            })}
        </div>
    );
}

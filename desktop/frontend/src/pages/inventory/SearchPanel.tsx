import { type ReactNode, useMemo, useState } from "react";
import { hashKey } from "@tanstack/react-query";
import { toast } from "sonner";

import DataTable, { type ServerColumn, type TableSelection } from "@/components/DataTable";
import { FilterMenu } from "@/components/DataTableToolbar";
import HostLink from "@/components/HostLink";
import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useCurrentProject } from "@/layout/ProjectShell";
import { type InventoryExport, type InventoryRedaction, type Page, exportInventoryBlob } from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";
import { useHostFilter } from "@/lib/queries/hosts";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { saveBlob } from "@/lib/saveBlob";
import { FIXED_TABLE } from "@/lib/useTableState";
import { RedactionNotice } from "@/pages/host/plugins/shared/InventoryNotice";
import type { InventoryKind } from "@/lib/inventoryKinds";
import { type Noun, nameOf, spaced } from "@/lib/nouns";
import { type T, useT } from "@/i18n";

import NotUpdated from "./NotUpdated";

/** What a match says of the host it is on. */
interface OnHost {
    host_id: string;
    hostname: string;
}

interface SearchPage<R> extends Page<R> {
    redaction: InventoryRedaction;
    masked_values?: number;
}

/** One kind of search over the project's hosts. */
interface Props<D, R extends OnHost, P extends SearchPage<R>> {
    /** Names the results in test ids and in the query cache. */
    id: string;
    /** One result, in lower case. */
    noun: Noun;
    /** What it searches. */
    kind: InventoryKind;
    /** The view of a host that its results link to. */
    view: string;
    /** The form before anything is typed. */
    blank: D;
    /** change is for what is typed, which waits for Search; choose for what
     *  is picked from a list, which applies at once. */
    fields: (draft: D, change: (to: Partial<D>) => void, choose: (to: Partial<D>) => void) => ReactNode;
    search: (projectID: string, draft: D, cursor?: string) => Promise<P & Page<R>>;
    columns: (t: T) => readonly ServerColumn<R>[];
    rowID: (row: R) => string;
    total?: (pages: readonly P[]) => number;
    /** What else to say about the pages loaded so far. */
    note?: (pages: readonly P[]) => ReactNode;
    /** What can be done with results that are ticked. */
    selection?: TableSelection<R>;
    export?: { kind: InventoryExport; params: (draft: D) => URLSearchParams };
}

/**
 * SearchPanel is a search over what the project's hosts have in the
 * inventory. It opens on everything there is. What is typed is searched
 * for when it is submitted, not while typing: each search is audited, and
 * the text may be a secret, so it is not kept in the URL either. For the
 * same reason nothing is searched again by itself.
 */
export default function SearchPanel<D extends object, R extends OnHost, P extends SearchPage<R>>(
    props: Props<D, R, P>,
) {
    const t = useT();
    const { id, noun, blank, fields, search, note, total, view, columns: ownColumns } = props;
    const project = useCurrentProject();
    const [draft, setDraft] = useState(blank);
    const [asked, setAsked] = useState(blank);
    const page = usePagedList<R, P>(
        qk.inventorySearch(project.id, id, asked),
        (cursor) => search(project.id, asked, cursor),
        { keepPrevious: true, once: true },
    );
    const pages = page.data?.pages ?? [];
    const columns = useMemo(
        () => [hostColumn<R>(t, project.slug, view), ...ownColumns(t)],
        [t, project.slug, view, ownColumns],
    );
    const said = note?.(pages);
    const same = (a: D, b: D) => hashKey([a]) === hashKey([b]);
    const submitted = same(asked, draft);
    const change = (to: Partial<D>) => setDraft((d) => ({ ...d, ...to }));
    const choose = (to: Partial<D>) => {
        change(to);
        // Without what is typed but not submitted.
        setAsked((a) => ({ ...a, ...to }));
    };
    return (
        <>
            <form
                role="search"
                className="flex flex-wrap items-center gap-2"
                onSubmit={(e) => {
                    e.preventDefault();
                    // The same search again is another search.
                    if (submitted) void page.refetch();
                    else setAsked(draft);
                }}
            >
                {fields(draft, change, choose)}
                {/* Another search need not wait for this one. */}
                <Button type="submit" size="sm" loading={submitted && page.isFetching && !page.loadingMore}>
                    {t("inventory:search.do")}
                </Button>
            </form>
            <NotUpdated kinds={[props.kind]} />
            {page.first && <RedactionNotice redaction={page.first.redaction} masked={page.first.masked_values} />}
            {said && (
                <p role="note" className="text-sm text-text-secondary">
                    {said}
                </p>
            )}
            <DataTable<R>
                mode="server"
                id={id}
                noun={noun}
                state={FIXED_TABLE}
                columns={columns}
                page={page}
                total={pages.length > 0 ? total?.(pages) : undefined}
                rowID={props.rowID}
                selection={props.selection}
                toolbar={
                    props.export &&
                    !(page.error && !page.first) && (
                        <ExportButtons kind={props.export.kind} params={page.first ? props.export.params(asked) : null} />
                    )
                }
                empty={<StateView state="empty" title={t(same(asked, blank) ? "inventory:search.none" : "inventory:search.noMatch", { what: spaced(nameOf(t, noun, 1)) })} />}
            />
        </>
    );
}

const hostColumn = <R extends OnHost>(t: T, slug: string, view: string): ServerColumn<R> => ({
    id: "host",
    header: t("inventory:column.host"),
    primary: true,
    cell: (r) => <HostLink project={slug} id={r.host_id} name={r.hostname} view={view} />,
});

/** SearchField is a text field of a search form. */
export function SearchField({
    label,
    className = "w-36",
    value,
    onChange,
}: {
    label: string;
    className?: string;
    value: string;
    onChange: (value: string) => void;
}) {
    return (
        <Input
            data-search-field
            aria-label={label}
            placeholder={label}
            value={value}
            onChange={(e) => onChange(e.target.value)}
            className={`h-8 ${className}`}
        />
    );
}

/** HostField limits a search to one host. */
export function HostField({ value, onChange }: { value: readonly string[]; onChange: (ids: readonly string[]) => void }) {
    const t = useT();
    const host = useHostFilter(useCurrentProject().id, value);
    const name = host.options?.find((o) => value.includes(o.value))?.label;
    return (
        <FilterMenu
            filter={{ ...host, id: "host", label: name ? t("inventory:search.hostIs", { name }) : t("inventory:column.host"), text: t("inventory:findHost") }}
            on={value}
            set={onChange}
        />
    );
}

/** The results that params ask for, over more pages than are shown; null
 *  while there is nothing to export. */
export function ExportButtons({ kind, params }: { kind: InventoryExport; params: URLSearchParams | null }) {
    const t = useT();
    const project = useCurrentProject();
    const [busy, setBusy] = useState(false);
    const run = async (format: "csv" | "json") => {
        if (!params) return;
        setBusy(true);
        try {
            const { blob, truncated } = await exportInventoryBlob(project.id, kind, params, format);
            saveBlob(blob, `inventory-${kind}-${project.slug}.${format}`);
            if (truncated) toast.warning(t("inventory:export.truncated"));
            else toast.success(t("inventory:export.done", { format: format.toUpperCase() }));
        } catch (e) {
            toast.error(t("inventory:export.failed", { error: humanizeError(e) }));
        } finally {
            setBusy(false);
        }
    };
    return (
        <div className="flex gap-2">
            {(["csv", "json"] as const).map((f) => (
                <Button key={f} size="sm" variant="outline" disabled={!params || busy} onClick={() => void run(f)}>
                    {t("inventory:export.do", { format: f.toUpperCase() })}
                </Button>
            ))}
        </div>
    );
}

import { type ReactNode, useMemo, useState } from "react";
import { Search } from "lucide-react";
import { toast } from "sonner";

import DataTable, { type ServerColumn } from "@/components/DataTable";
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
import { FIXED_TABLE } from "@/lib/useTableState";
import { RedactionNotice } from "@/pages/host/plugins/shared/InventoryNotice";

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
    noun: string;
    /** The view of a host that its results link to. */
    view: string;
    /** The form before anything is typed. */
    blank: D;
    fields: (draft: D, change: (to: Partial<D>) => void) => ReactNode;
    /** False: there is not enough to search for. */
    ready?: (draft: D) => boolean;
    search: (projectID: string, draft: D, cursor?: string) => Promise<P & Page<R>>;
    columns: readonly ServerColumn<R>[];
    rowID: (row: R) => string;
    total?: (pages: readonly P[]) => number;
    /** What else to say about the pages loaded so far. */
    note?: (pages: readonly P[]) => ReactNode;
    export?: { kind: InventoryExport; params: (draft: D) => URLSearchParams };
}

/**
 * SearchPanel is a search over what the project's hosts have in the
 * inventory. It runs when it is submitted, not while typing: each one is
 * audited, and what is searched for may be a secret, so it is not kept in
 * the URL either.
 */
export default function SearchPanel<D extends object, R extends OnHost, P extends SearchPage<R>>(
    props: Props<D, R, P>,
) {
    const { id, noun, blank, fields, ready, search, note, total } = props;
    const project = useCurrentProject();
    const [draft, setDraft] = useState(blank);
    const [asked, setAsked] = useState<D | null>(null);
    const page = usePagedList<R, P>(
        qk.inventorySearch(project.id, id, asked),
        (cursor) => search(project.id, asked!, cursor),
        { enabled: asked !== null, keepPrevious: true },
    );
    const pages = page.data?.pages ?? [];
    const columns = useMemo(
        () => [hostColumn<R>(project.slug, props.view), ...props.columns],
        [project.slug, props.view, props.columns],
    );
    const said = note?.(pages);
    return (
        <>
            <div className="flex flex-wrap items-start justify-between gap-2">
                <form
                    role="search"
                    className="flex min-w-0 flex-wrap items-center gap-2"
                    onSubmit={(e) => {
                        e.preventDefault();
                        // The same search again is another search.
                        if (asked === draft) void page.refetch();
                        else setAsked(draft);
                    }}
                >
                    {fields(draft, (to) => setDraft((d) => ({ ...d, ...to })))}
                    <Button type="submit" size="sm" loading={page.isFetching && !page.loadingMore} disabled={ready && !ready(draft)}>
                        Search
                    </Button>
                </form>
                {props.export && <ExportButtons {...props.export} asked={asked} />}
            </div>
            {page.first && <RedactionNotice redaction={page.first.redaction} masked={page.first.masked_values} />}
            {said && (
                <p role="note" className="text-sm text-text-secondary">
                    {said}
                </p>
            )}
            {asked ? (
                <DataTable<R>
                    mode="server"
                    id={id}
                    noun={noun}
                    state={FIXED_TABLE}
                    columns={columns}
                    page={page}
                    total={pages.length > 0 ? total?.(pages) : undefined}
                    rowID={props.rowID}
                    empty={<StateView state="empty" title={`No ${noun} matches`} />}
                />
            ) : (
                <StateView
                    state="empty"
                    icon={<Search />}
                    title="Nothing searched for yet"
                    description="Every search is recorded in the activity log."
                />
            )}
        </>
    );
}

const hostColumn = <R extends OnHost>(slug: string, view: string): ServerColumn<R> => ({
    id: "host",
    header: "Host",
    primary: true,
    cell: (r) => <HostLink project={slug} id={r.host_id} name={r.hostname} view={view} />,
});

/** SearchField is a text or date field of a search form. */
export function SearchField({
    label,
    type = "text",
    className = "w-36",
    value,
    onChange,
}: {
    label: string;
    type?: "text" | "date";
    className?: string;
    value: string;
    onChange: (value: string) => void;
}) {
    return (
        <Input
            aria-label={label}
            placeholder={label}
            title={type === "date" ? `${label}, in UTC` : undefined}
            type={type}
            value={value}
            onChange={(e) => onChange(e.target.value)}
            className={`h-8 ${className}`}
        />
    );
}

/** HostField limits a search to one host. */
export function HostField({ value, onChange }: { value: readonly string[]; onChange: (ids: readonly string[]) => void }) {
    const host = useHostFilter(useCurrentProject().id, value);
    const name = host.options?.find((o) => value.includes(o.value))?.label;
    return (
        <FilterMenu
            filter={{ ...host, id: "host", label: name ? `Host: ${name}` : "Host", text: "Find a host" }}
            on={value}
            set={onChange}
        />
    );
}

/** The results of the search that ran, over more pages than are shown;
 *  there is nothing to export before. */
function ExportButtons<D>({
    kind,
    params,
    asked,
}: {
    kind: InventoryExport;
    params: (draft: D) => URLSearchParams;
    asked: D | null;
}) {
    const project = useCurrentProject();
    const [busy, setBusy] = useState(false);
    const run = async (format: "csv" | "json") => {
        if (!asked) return;
        setBusy(true);
        try {
            const blob = await exportInventoryBlob(project.id, kind, params(asked), format);
            saveBlob(blob, `inventory-${kind}-${project.slug}.${format}`);
            toast.success(`Exported as ${format.toUpperCase()}`);
        } catch (e) {
            toast.error(`export: ${humanizeError(e)}`);
        } finally {
            setBusy(false);
        }
    };
    return (
        <div className="flex gap-2">
            {(["csv", "json"] as const).map((f) => (
                <Button key={f} size="sm" variant="outline" disabled={!asked || busy} onClick={() => void run(f)}>
                    Export {f.toUpperCase()}
                </Button>
            ))}
        </div>
    );
}

function saveBlob(blob: Blob, filename: string) {
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = filename;
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 1_000);
}

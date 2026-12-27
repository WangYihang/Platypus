import { type ReactNode, useMemo, useState } from "react";
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import CheckboxLabel from "@/components/CheckboxLabel";
import type { CompleteColumn } from "@/components/DataTable";
import StateView from "@/components/StateView";
import { invokePluginRPC } from "@/lib/api/agents/plugins";
import { qk } from "@/lib/queryKeys";
import { type TableSort, toggled, useTableState } from "@/lib/useTableState";

import { useWhyNot } from "../../HostContext";
import type { PluginUIProps } from "../registry";
import { ActingState, type ActingNow, actDone, actFailed, actKey, useActing } from "./acting";
import LiveTable, { type LiveRows } from "./LiveTable";
import { MetaStrip, useRefreshInterval } from "./MetaStrip";
import RowActions, { type RowAction } from "./RowActions";
import { type Noun, written } from "@/lib/nouns";
import { type T, useT } from "@/i18n";

/** What every list RPC of a system plugin may say beside its rows. */
export interface PluginAnswer {
    error?: string;
    /** From a paged one: how many there are, and whether this was all. */
    totalCount?: number;
    hasMore?: boolean;
}

/** What an action RPC says. One that ran a command may have failed without an `error`:
 *  then ok is false, and the exit code and the output say why. */
interface ActionAnswer {
    ok?: boolean;
    /** The server has stopped waiting, and the host goes on. */
    still_working?: boolean;
    exitCode?: number;
    output?: string;
    error?: string;
}

function actionFailure(t: T, { ok, still_working: goesOn, exitCode = 0, output, error }: ActionAnswer): string | undefined {
    if (goesOn) return t("system:shared.actions.stillWorking");
    if (error) return error;
    if (ok !== false && exitCode === 0) return undefined;
    return output?.trim() || t("system:shared.actions.failed", { code: exitCode });
}

type Plugin = Pick<PluginUIProps, "projectID" | "hostID" | "agentID" | "pluginID" | "active">;

interface Props<Resp extends PluginAnswer, Row extends object> {
    plugin: Plugin;
    method: string;
    id: string;
    noun: Noun;
    columns: readonly CompleteColumn<Row>[];
    rowsFrom: (resp: Resp) => readonly Row[] | undefined;
    rowID: (row: Row) => string;
    /** Rows that the plugin does not list, read each time with its own. */
    more?: () => Promise<readonly Row[]>;
    /** The order without a choice of the user. A constant. */
    defaultSort?: TableSort;
    /** The placeholder of the search box. */
    search?: string;
    /** What else can be asked for: rows left out unless it is on. */
    toggles?: readonly { id: string; label: string }[];
    /** The request, with the toggles that are on. */
    request?: (on: readonly string[]) => object;
    /** The RPC answers in pages, by offset and limit. */
    paged?: boolean;
    /** How many there are if an RPC without pages left some out. */
    cutFrom?: (resp: Resp) => number | undefined;
    /** The request field that searches on the host, for a list too long to
     *  be read whole. */
    hostSearch?: string;
    /** What can be done to a row, for who may run commands on the host. */
    actions?: readonly RowAction<Row>[];
    /** The column that says instead what is being done to the row. */
    stateColumn?: string;
    /** A remark beside the toggles, such as a link to a related view. */
    aside?: ReactNode;
    /** How often to ask again unless the user chose; 0 is never. */
    refreshMs?: number;
    empty: string;
}

const PAGE_ROWS = 1000;
/** Where reading page after page stops. */
export const MAX_ROWS = 5000;

/**
 * PluginTable lists what an RPC of a system plugin returns for one host,
 * with buttons that act on a row through the same plugin.
 */
export default function PluginTable<Resp extends PluginAnswer, Row extends object>(props: Props<Resp, Row>) {
    // By its id: in the place of another list, it must not begin with the rows of that one.
    return <PluginList key={props.id} {...props} />;
}

function PluginList<Resp extends PluginAnswer, Row extends object>(props: Props<Resp, Row>) {
    const t = useT();
    const { plugin, toggles, refreshMs = 0 } = props;
    const { effectiveMs, chooseInterval } = useRefreshInterval(plugin.pluginID, plugin.agentID, refreshMs);
    const [on, setOn] = useState<readonly string[]>([]);
    const filterIDs = useMemo(() => props.columns.filter((c) => c.filter).map((c) => c.id), [props.columns]);
    const state = useTableState(filterIDs, props.defaultSort);
    const { query, data, searches } = usePluginList(props, on, state.q.trim(), effectiveMs);
    const columns = useColumns(props);
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
            <MetaStrip
                dataUpdatedAt={query.dataUpdatedAt}
                intervalMs={effectiveMs}
                onIntervalChange={chooseInterval}
            >
                {toggles?.map(({ id, label }) => (
                    <CheckboxLabel key={id} checked={on.includes(id)} onChange={() => setOn(toggled(on, id))}>
                        {label}
                    </CheckboxLabel>
                ))}
                {props.aside}
            </MetaStrip>
            <LiveTable<Row>
                id={props.id}
                noun={props.noun}
                state={state}
                columns={columns}
                data={data}
                query={query}
                rowID={props.rowID}
                search={searches === "nowhere" ? undefined : props.search}
                partNote={({ rows, of }) => partNote(t, rows.length, of, searches === "host", state.q.trim() !== "")}
                empty={<StateView state="empty" title={props.empty} />}
            />
        </div>
    );
}

interface Doing<Row> extends ActingNow {
    does: RowAction<Row>;
    row: Row;
}

// useRowActions does something to a row. The server goes on with it when the page is left.
function useRowActions<Resp extends PluginAnswer, Row extends object>({ plugin, method, actions }: Props<Resp, Row>) {
    const t = useT();
    const queryClient = useQueryClient();
    const at = [plugin.projectID, plugin.hostID, "service"] as const;
    const reload = () => void queryClient.invalidateQueries({ queryKey: listKey({ plugin, method }) });
    const acting = useActing(at, plugin.active && !!actions, reload);
    const { mutate } = useMutation({
        mutationKey: actKey(at),
        mutationFn: async ({ does, row }: Doing<Row>) => {
            const why = actionFailure(t, await call<ActionAnswer>(plugin, does.method, does.args(row)));
            if (why) throw new Error(why);
        },
        onSuccess: (_, { does, target }) => actDone(t, `${does.label} ${target}`),
        onError: (e, { does, target }) => actFailed(t, `${does.label} ${target}`, e),
        // Also after a failure: a failed restart leaves another state.
        onSettled: () => {
            reload();
            void queryClient.invalidateQueries({ queryKey: qk.inventoryStatus(plugin.projectID, plugin.hostID) });
        },
    });
    return { acting, mutate };
}

// useColumns are the columns, with the actions of a row as the last one.
function useColumns<Resp extends PluginAnswer, Row extends object>(props: Props<Resp, Row>) {
    const t = useT();
    const { columns, actions, rowID, stateColumn } = props;
    const { acting, mutate } = useRowActions(props);
    const why = useWhyNot("hosts:exec");
    return useMemo((): readonly CompleteColumn<Row>[] => {
        if (!actions) return columns;
        const withState = (c: CompleteColumn<Row>): CompleteColumn<Row> => ({
            ...c,
            cell: (row) => {
                const now = acting(rowID(row));
                return now ? <ActingState {...now} /> : c.cell(row);
            },
        });
        return [
            ...columns.map((c) => (c.id === stateColumn ? withState(c) : c)),
            {
                id: "actions",
                header: t("system:shared.actions.header"),
                actions: true,
                phone: "beside",
                cell: (row) => (
                    <RowActions
                        row={row}
                        name={rowID(row)}
                        actions={actions}
                        why={why}
                        busy={!!acting(rowID(row))}
                        run={(does) => mutate({ does, row, target: rowID(row), action: does.id })}
                    />
                ),
            },
        ];
    }, [t, columns, actions, stateColumn, why, rowID, acting, mutate]);
}

function partNote(t: T, rows: number, of: LiveRows<unknown>["of"], onHost: boolean, searching: boolean) {
    const n = written(rows);
    if (searching && of === rows) return t("system:shared.part.found", { n });
    const cut = typeof of === "number" ? t("system:shared.part.cut", { n, all: written(of) }) : t("system:shared.part.cutUnknown", { n });
    return cut + (onHost ? t("common:space") + t("system:shared.part.searchesAll") : "");
}

/**
 * usePluginList reads the whole list, for the browser to search. Where it
 * is too long for that the host searches, if its plugin can.
 */
function usePluginList<Resp extends PluginAnswer, Row extends object>(
    props: Props<Resp, Row>,
    on: readonly string[],
    q: string,
    every: number,
) {
    const { plugin, hostSearch = "" } = props;
    const enabled = plugin.active && plugin.agentID !== "";
    const request = props.request?.(on) ?? {};
    const all = usePluginRows(props, request, { enabled, every });
    const cut = all.data?.of !== undefined;
    const onHost = cut && hostSearch !== "";
    const searching = onHost && q !== "";
    const found = usePluginRows(props, { ...request, [hostSearch]: q }, { enabled: enabled && searching, every });
    const query = searching ? found : all;
    // What the host found may be whole, but is not for the browser to
    // search: the host also looks at what no column shows.
    const data = query.data && onHost ? { ...query.data, of: query.data.of ?? query.data.rows.length } : query.data;
    const searches: "browser" | "host" | "nowhere" = onHost ? "host" : cut ? "nowhere" : "browser";
    return { query, data, searches };
}

const listKey = ({ plugin: p, method }: { plugin: Plugin; method: string }) =>
    ["plugin-rpc", p.projectID, p.agentID, p.pluginID, method] as const;

function usePluginRows<Resp extends PluginAnswer, Row extends object>(
    props: Props<Resp, Row>,
    request: object,
    { enabled, every }: { enabled: boolean; every: number },
) {
    return useQuery({
        // With the id: two lists may take their rows from one answer.
        queryKey: [...listKey(props), props.id, request],
        queryFn: async ({ signal }) => {
            const [own, more] = await Promise.all([everyRow(props, request, signal), props.more?.()]);
            return more ? { ...own, rows: [...own.rows, ...more] } : own;
        },
        enabled,
        placeholderData: keepPreviousData,
        refetchInterval: enabled && every > 0 && every,
        refetchOnWindowFocus: false,
        retry: false,
    });
}

const call = <Resp,>({ projectID, agentID, pluginID }: Plugin, method: string, request: object, signal?: AbortSignal) =>
    invokePluginRPC<Resp>(projectID, agentID, pluginID, method, request, { signal });

async function everyRow<Resp extends PluginAnswer, Row extends object>(
    { plugin, method, rowsFrom, paged, cutFrom }: Props<Resp, Row>,
    request: object,
    signal: AbortSignal,
): Promise<LiveRows<Row>> {
    const rows: Row[] = [];
    for (;;) {
        const page = paged ? { offset: rows.length, limit: PAGE_ROWS } : {};
        const resp = await call<Resp>(plugin, method, { ...request, ...page }, signal);
        const got = rowsFrom(resp) ?? [];
        rows.push(...got);
        // Without rows, why there are none.
        if (rows.length === 0 && resp.error) throw new Error(resp.error);
        if (!paged) return { rows, of: cutFrom?.(resp) };
        if (!resp.hasMore || got.length === 0) return { rows };
        if (rows.length >= MAX_ROWS) return { rows, of: resp.totalCount ?? "unknown" };
    }
}

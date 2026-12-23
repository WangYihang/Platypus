import { type ReactNode, useMemo } from "react";
import { useQuery } from "@tanstack/react-query";
import { Power } from "lucide-react";
import { Link } from "react-router-dom";

import DataList from "@/components/DataList";
import DataTable from "@/components/DataTable";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import {
    type AutostartEntry,
    type AutostartPage,
    type HostAutostart,
    getHostAutostart,
    listHostAutostart,
    refreshHostAutostart,
} from "@/lib/api";
import { formatBytes } from "@/lib/format";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { type TableState, useTableState } from "@/lib/useTableState";

import { formatModeDetail } from "../../files/paths";
import type { PluginUIProps } from "../registry";
import AuditFindings, { AuditCoverage } from "../shared/AuditFindings";
import AuditHead from "../shared/AuditHead";
import FileLink, { linkClass, useMayOpen } from "../shared/FileLink";
import HiddenValue from "../shared/HiddenValue";
import { RedactionNotice } from "../shared/InventoryNotice";
import { ShowFlagged, flagLabel, flagQuery, labelled } from "../shared/flags";
import { FLAGS, at, autostartColumns } from "./autostartColumns";
import { locale, t, type TextKey, useT } from "@/i18n";
import Trans from "@/i18n/Trans";

const FILTERS = ["kind", "user", "flags", "scope"] as const;
type Filters = TableState<(typeof FILTERS)[number]>;

// AutostartView is the stored inventory of what starts by itself on the host
// and of what sudo allows (#443). Services and Scheduled tasks are the live
// lists.
export default function AutostartView({ projectID, hostID, active }: PluginUIProps) {
    const t = useT();
    const key = qk.hostAutostart(projectID, hostID);
    const query = useQuery({ queryKey: key, queryFn: () => getHostAutostart(projectID, hostID), enabled: active });
    const state = useTableState(FILTERS);
    const audit = query.data;
    if (!audit) {
        return <StateView state="loading" what={t("system:autostart.these")} error={query.error} onRetry={query.refetch} />;
    }
    const showEntries = (flag: string) => {
        state.setFilter("flags", [flag]);
        document.getElementById("autostart-entries")?.scrollIntoView({ block: "start" });
    };
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-7">
            <AuditHead
                projectID={projectID}
                hostID={hostID}
                active={active}
                kind="autostart"
                audit={audit}
                query={query}
                queryKey={key}
                collect={() => refreshHostAutostart(projectID, hostID)}
                collected={(res) => t("system:autostart.collected", { count: res.entries })}
            />
            {audit.collected ? (
                <>
                    <AuditFindings
                        audit={audit}
                        more={(finding) => (
                            <ShowFlagged finding={finding} labels={labelled(FLAGS)} noun="entry" show={showEntries} />
                        )}
                    />
                    <Entries projectID={projectID} hostID={hostID} active={active} audit={audit} state={state} />
                    <Coverage audit={audit} />
                </>
            ) : (
                <StateView
                    state="empty"
                    icon={<Power />}
                    title={t("system:autostart.notCollected")}
                    description={t("system:autostart.hint")}
                />
            )}
        </div>
    );
}

function Entries({
    projectID,
    hostID,
    active,
    audit,
    state,
}: Pick<PluginUIProps, "projectID" | "hostID" | "active"> & { audit: HostAutostart; state: Filters }) {
    const t = useT();
    const { kind, user, flags, scope } = state.filters;
    const filter = {
        q: state.q.trim(),
        kind,
        user: user[0],
        scope: scope[0],
        ...flagQuery(flags),
    };
    const entries = usePagedList<AutostartEntry, AutostartPage>(
        // Below the head's key, so collecting reloads both.
        [...qk.hostAutostart(projectID, hostID), "entries", filter],
        (cursor) => listHostAutostart(projectID, hostID, filter, cursor),
        { enabled: active, keepPrevious: true },
    );
    const columns = useMemo(() => autostartColumns(t, audit.users), [t, audit.users]);
    const first = entries.first;
    return (
        <div id="autostart-entries">
            <Section title={t("system:autostart.entries")} aside={<LiveViews />}>
                <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
                    <RedactionNotice
                        redaction={first?.redaction}
                        masked={first?.masked_values}
                        hidden={t("system:autostart.commandsHidden")}
                    />
                    <DataTable<AutostartEntry>
                        mode="server"
                        id="autostart"
                        noun="entry"
                        state={state}
                        columns={columns}
                        page={entries}
                        total={first?.total}
                        totalUnfiltered={audit.entries_total}
                        rowID={(e) => String(e.seq)}
                        search={t(first?.commands_searched ? "system:autostart.searchCommands" : "system:autostart.search")}
                        detail={(e) => <Details entry={e} />}
                        empty={<StateView state="empty" title={t("system:autostart.none")} />}
                    />
                </div>
            </Section>
        </div>
    );
}

function LiveViews() {
    return (
        <Trans
            k="system:autostart.liveViews"
            parts={{
                services: <Link to="../services" relative="path" className={linkClass} />,
                tasks: <Link to="../tasks" relative="path" className={linkClass} />,
            }}
        />
    );
}

// Details are what a row has no room for. The text of a script is not
// collected, so its file is a click away.
function Details({ entry: e }: { entry: AutostartEntry }) {
    const t = useT();
    const mayOpen = useMayOpen();
    const flagged = (e.flags ?? []).filter((f) => f.lines?.length);
    const owner = e.uid === undefined ? t("system:shared.notReported") : `${e.uid}:${e.gid ?? "?"}`;
    const live = liveView(e);
    return (
        <DataList
            items={[
                {
                    label: t("system:autostart.commands"),
                    value: e.commands.length ? (
                        <ul className="grid gap-1">
                            {e.commands.map((c, i) => (
                                <li key={i} className="text-xs">
                                    {c.directive && <span className="text-text-secondary">{c.directive} </span>}
                                    <HiddenValue value={c.command} />
                                </li>
                            ))}
                        </ul>
                    ) : (
                        t(mayOpen ? "system:autostart.textStaysOpen" : "system:autostart.textStays")
                    ),
                },
                ...(e.truncated ? [{ label: t("system:autostart.cut"), value: t("system:autostart.cutWhy") }] : []),
                { label: t("system:columns.file"), value: <FileLink path={e.path}>{at(e)}</FileLink> },
                ...(e.other_files?.length
                    ? [
                          {
                              label: t("system:autostart.alsoFrom"),
                              value: (
                                  <ul>
                                      {e.other_files.map((f) => (
                                          <li key={f}>
                                              <FileLink path={f} />
                                          </li>
                                      ))}
                                  </ul>
                              ),
                          },
                      ]
                    : []),
                ...flagged.map((f) => ({
                    label: flagLabel(labelled(FLAGS), f.flag),
                    value: linesOf(f),
                })),
                { label: t("system:autostart.owner"), value: owner },
                {
                    label: t("system:columns.mode"),
                    value: <span className="font-mono">{formatModeDetail({ mode: e.mode, isDir: false, isSymlink: false })}</span>,
                },
                { label: t("system:autostart.changed"), value: new Date(e.mtime_unix * 1000).toLocaleString(locale()) },
                { label: t("system:columns.size"), value: formatBytes(e.size) },
                ...(live ? [{ label: t("system:autostart.live"), value: live }] : []),
            ]}
        />
    );
}

const linesOf = ({ lines = [], count = 0 }: { lines?: number[]; count?: number }) => {
    const shown = lines.join(t("system:shared.listComma"));
    const n = count - lines.length;
    return n > 0 ? t("system:autostart.linesAndMore", { lines: shown, n }) : t("system:autostart.lines", { lines: shown, count });
};

// liveView leads to the entry in the list the host answers now.
function liveView(e: AutostartEntry): ReactNode {
    const to = (view: string, q: string, label: string) => (
        <Link to={`../${view}?q=${encodeURIComponent(q)}`} relative="path" className={linkClass}>
            {label}
        </Link>
    );
    if (e.kind === "cron") return to("tasks", e.path, t("system:autostart.openInTasks"));
    // Services lists services only: a timer's is named like it.
    if (e.kind === "systemd" && e.scope === "system") {
        return to("services", e.name.replace(/\.[a-z]+$/, ".service"), t("system:autostart.openInServices"));
    }
    return null;
}

const COUNTS: Record<string, TextKey> = {
    systemd_units_not_started: "system:autostart.notListed.notStarted",
    systemd_units_masked: "system:autostart.notListed.masked",
    init_scripts_replaced: "system:autostart.notListed.replaced",
};

// Coverage says what the entries do not show, so that an absence is not
// taken for an answer.
function Coverage({ audit }: { audit: HostAutostart }) {
    const t = useT();
    return (
        <AuditCoverage
            audit={audit}
            counts={COUNTS}
            of="file"
        >
            {t("system:autostart.coverage")}
        </AuditCoverage>
    );
}

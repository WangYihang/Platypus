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

import { useHostContext } from "../../HostContext";
import { formatMode, formatModeOctal } from "../../files/paths";
import type { PluginUIProps } from "../registry";
import AuditFindings, { Unread } from "../shared/AuditFindings";
import AuditHead from "../shared/AuditHead";
import HiddenValue from "../shared/HiddenValue";
import { RedactionNotice } from "../shared/InventoryNotice";
import { ShowFlagged, flagLabel, flagQuery } from "../shared/flags";
import { FLAG_LABEL, at, autostartColumns } from "./autostartColumns";

const FILTERS = ["kind", "user", "flags", "scope"] as const;
type Filters = TableState<(typeof FILTERS)[number]>;

// AutostartView is the stored inventory of what starts by itself on the host
// and of what sudo allows (#443). Services and Scheduled tasks are the live
// lists.
export default function AutostartView({ projectID, hostID, active }: PluginUIProps) {
    const key = qk.hostAutostart(projectID, hostID);
    const query = useQuery({ queryKey: key, queryFn: () => getHostAutostart(projectID, hostID), enabled: active });
    const state = useTableState(FILTERS);
    const audit = query.data;
    if (!audit) {
        return <StateView state="loading" what="what starts by itself" error={query.error} onRetry={query.refetch} />;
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
                collected={(res) => `${res.entries} entries`}
                notes={
                    audit.owners_missing
                        ? ["The agent is too old to say who owns a file, so files of another user are not found. Upgrade it."]
                        : []
                }
            />
            {audit.collected ? (
                <>
                    <AuditFindings
                        audit={audit}
                        more={(finding) => (
                            <ShowFlagged finding={finding} labels={FLAG_LABEL} what="entries" show={showEntries} />
                        )}
                    />
                    <Entries projectID={projectID} hostID={hostID} active={active} audit={audit} state={state} />
                    <Coverage audit={audit} />
                </>
            ) : (
                <StateView
                    state="empty"
                    icon={<Power />}
                    title="What starts by itself was not collected yet"
                    description="It is read when the agent connects, on a schedule, and with “Collect now”. The text of scripts and startup files stays on the host."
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
    const columns = useMemo(() => autostartColumns(audit.users), [audit.users]);
    const first = entries.first;
    return (
        <div id="autostart-entries">
            <Section title="Entries" aside={<LiveViews />}>
                <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
                    <RedactionNotice
                        redaction={first?.redaction}
                        masked={first?.masked_values}
                        hidden="Commands are hidden, and the search does not look into them"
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
                        search={first?.commands_searched ? "Search name, file, user or command" : "Search name, file or user"}
                        detail={(e) => <Details entry={e} />}
                        empty={<StateView state="empty" title="Nothing starts by itself" />}
                    />
                </div>
            </Section>
        </div>
    );
}

function LiveViews() {
    return (
        <>
            As of the last collection. Live:{" "}
            <Link to="../services" relative="path" className={linkClass}>
                Services
            </Link>
            ,{" "}
            <Link to="../tasks" relative="path" className={linkClass}>
                Scheduled tasks
            </Link>
        </>
    );
}

const linkClass = "underline underline-offset-2 hover:text-text-primary";

const useMayOpen = () => useHostContext().access.can("files:read");

function FileLink({ path, children }: { path: string; children?: ReactNode }) {
    if (!useMayOpen()) {
        return <span className="font-mono wrap-anywhere">{children ?? path}</span>;
    }
    return (
        <Link
            to={`../files?file=${encodeURIComponent(path)}`}
            relative="path"
            title="Open in Files"
            className={`font-mono wrap-anywhere ${linkClass}`}
        >
            {children ?? path}
        </Link>
    );
}

// Details are what a row has no room for. The text of a script is not
// collected, so its file is a click away.
function Details({ entry: e }: { entry: AutostartEntry }) {
    const mayOpen = useMayOpen();
    const flagged = (e.flags ?? []).filter((f) => f.lines?.length);
    const owner = e.uid === undefined ? "Not reported" : `${e.uid}:${e.gid ?? "?"}`;
    const live = liveView(e);
    return (
        <DataList
            items={[
                {
                    label: "Commands",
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
                        mayOpen ? "The text stays on the host. Open the file to see it." : "The text stays on the host."
                    ),
                },
                ...(e.truncated ? [{ label: "Cut", value: "The commands were too long or too many to collect in full." }] : []),
                { label: "File", value: <FileLink path={e.path}>{at(e)}</FileLink> },
                ...(e.other_files?.length
                    ? [
                          {
                              label: "Also from",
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
                    label: flagLabel(FLAG_LABEL, f.flag),
                    value: `${f.count === 1 ? "Line" : "Lines"} ${f.lines!.join(", ")}${more(f)}`,
                })),
                { label: "Owner (uid:gid)", value: owner },
                {
                    label: "Mode",
                    value: <span className="font-mono">{`${formatMode(e.mode, false, false)} (${formatModeOctal(e.mode)})`}</span>,
                },
                { label: "Changed", value: new Date(e.mtime_unix * 1000).toLocaleString() },
                { label: "Size", value: formatBytes(e.size) },
                ...(live ? [{ label: "Live", value: live }] : []),
            ]}
        />
    );
}

const more = ({ lines, count = 0 }: { lines?: number[]; count?: number }) => {
    const rest = count - (lines?.length ?? 0);
    return rest > 0 ? ` and ${rest} more` : "";
};

// liveView leads to the entry in the list the host answers now.
function liveView(e: AutostartEntry): ReactNode {
    const to = (view: string, q: string, label: string) => (
        <Link to={`../${view}?q=${encodeURIComponent(q)}`} relative="path" className={linkClass}>
            {label}
        </Link>
    );
    if (e.kind === "cron") return to("tasks", e.path, "Open in Scheduled tasks");
    // Services lists services only: a timer's is named like it.
    if (e.kind === "systemd" && e.scope === "system") {
        return to("services", e.name.replace(/\.[a-z]+$/, ".service"), "Open in Services");
    }
    return null;
}

const COUNTS: Record<string, string> = {
    systemd_units_not_started: "systemd units from packages that nothing starts",
    systemd_units_masked: "masked systemd units",
    init_scripts_replaced: "init scripts that a systemd unit replaces",
};

// Coverage says what the entries do not show, so that an absence is not
// taken for an answer.
function Coverage({ audit }: { audit: HostAutostart }) {
    const counts = Object.entries(audit.counts).filter(([, n]) => n > 0);
    return (
        <Section title="Coverage">
            <div className="grid gap-3">
                <p className="text-text-secondary">
                    Looked at: cron, at, systemd, init scripts, shell startup files, SSH rc files, desktop autostart and
                    sudoers. Not looked at: PAM, udev rules, kernel modules, ld.so.preload, inittab, transient systemd
                    units, and the hooks of package managers, network managers and git.
                </p>
                {counts.length > 0 && (
                    <p className="text-text-secondary">
                        Not listed: {counts.map(([k, v]) => `${v} ${COUNTS[k] ?? k.replaceAll("_", " ")}`).join(", ")}.
                    </p>
                )}
                <Unread
                    warnings={audit.warnings}
                    one="file or line"
                    many="files and lines"
                    none="Every file that was looked at could be read."
                />
            </div>
        </Section>
    );
}

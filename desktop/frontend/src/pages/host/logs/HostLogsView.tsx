import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Loader2 } from "lucide-react";
import { useTranslation } from "react-i18next";

import { font, palette, radius, space } from "../../../layout/theme";
import { humanizeError } from "../../../lib/humanizeError";
import {
    HostLogEntry,
    HostLogForwarding,
    HostLogsQuery,
    hostLogs,
} from "../../../lib/api/hostLogs";

export const HOST_LOGS_LIMIT = 200;
export const HOST_LOGS_REFRESH_MS = 5_000;

type SourceFilter = "" | "agent" | "plugin";

interface Props {
    projectID: string;
    hostID: string;
    /** Only this plugin's lines; hides the source filter. */
    plugin?: string;
    /** Poll while true (tab visible / drawer open). */
    active: boolean;
}

// HostLogsView shows the lines a host's agent forwarded to the server
// (#418): the agent's own warnings and its plugins' logs at or above
// the project's forwarding level. It reads the server's in-memory
// window, so it works the same whichever server replica the agent is
// linked to and never round-trips to the agent.
export default function HostLogsView({ projectID, hostID, plugin, active }: Props) {
    const { t } = useTranslation("logs");
    const [source, setSource] = useState<SourceFilter>("");
    const query: HostLogsQuery = {
        limit: HOST_LOGS_LIMIT,
        plugin,
        source: source === "" ? undefined : source,
    };
    const logs = useQuery({
        queryKey: ["host-logs", projectID, hostID, plugin ?? "", source],
        queryFn: () => hostLogs(projectID, hostID, query),
        enabled: active && hostID !== "",
        refetchInterval: active ? HOST_LOGS_REFRESH_MS : false,
        refetchOnWindowFocus: false,
        retry: false,
    });

    if (logs.isLoading) {
        return (
            <div style={{ display: "flex", justifyContent: "center", padding: space[6] }}>
                <Loader2 className="size-5 animate-spin" />
            </div>
        );
    }
    if (logs.error) {
        return (
            <div role="alert" style={{ padding: space[4], color: palette.danger }}>
                {humanizeError(logs.error)}
            </div>
        );
    }
    return (
        <div style={{ display: "flex", flexDirection: "column", gap: space[2] }}>
            <div style={{ display: "flex", alignItems: "center", gap: space[3] }}>
                {logs.data && <ForwardingNote forwarding={logs.data.forwarding} />}
                <span style={{ flex: 1 }} />
                {plugin === undefined && (
                    <select
                        aria-label={t("filter.all")}
                        value={source}
                        onChange={(e) => setSource(e.target.value as SourceFilter)}
                        style={selectStyle}
                    >
                        <option value="">{t("filter.all")}</option>
                        <option value="agent">{t("filter.agent")}</option>
                        <option value="plugin">{t("filter.plugin")}</option>
                    </select>
                )}
            </div>
            <LogLines entries={logs.data?.entries ?? []} />
        </div>
    );
}

const selectStyle = {
    padding: `${space[1]} ${space[2]}`,
    borderRadius: radius.sm,
    border: `1px solid ${palette.border}`,
    background: palette.surface,
    color: palette.textPrimary,
    fontSize: font.size.xs,
};

// forwardingMessage picks the one status line worth showing; null
// means "forwarding normally" and the level note is shown instead.
function forwardingMessage(f: HostLogForwarding): string | null {
    if (!f.supported) return "view.unsupported";
    if (f.level === "off") return "view.off";
    if (!f.streaming) return "view.notStreaming";
    return null;
}

function ForwardingNote({ forwarding }: { forwarding: HostLogForwarding }) {
    const { t } = useTranslation("logs");
    const key = forwardingMessage(forwarding);
    return (
        <span
            data-testid="host-logs-status"
            style={{ fontSize: font.size.xs, color: key ? palette.warning : palette.textMuted }}
        >
            {key
                ? t(key)
                : t("view.level", { level: t(`level.${forwarding.level}`) })}
        </span>
    );
}

function LogLines({ entries }: { entries: HostLogEntry[] }) {
    const { t } = useTranslation("logs");
    if (entries.length === 0) {
        return (
            <div style={{ fontSize: font.size.xs, color: palette.textMuted, padding: space[4] }}>
                {t("view.empty")}
            </div>
        );
    }
    return (
        <ol
            data-testid="host-logs-lines"
            style={{
                listStyle: "none",
                padding: 0,
                margin: 0,
                display: "flex",
                flexDirection: "column",
                gap: 2,
            }}
        >
            {entries.map((e, i) => (
                <LogLine key={i} entry={e} />
            ))}
        </ol>
    );
}

function formatTime(iso: string): string {
    return iso.replace("T", " ").replace(/\..+$|Z$/, "");
}

function LogLine({ entry }: { entry: HostLogEntry }) {
    return (
        <li
            style={{
                fontFamily: font.mono,
                fontSize: font.size.xs,
                color: levelColor(entry.level),
                whiteSpace: "pre-wrap",
                wordBreak: "break-word",
            }}
        >
            <span style={{ color: palette.textMuted }}>{formatTime(entry.time)}</span>{" "}
            <span style={{ fontWeight: 600 }}>{entry.level.toUpperCase()}</span>{" "}
            {entry.plugin && (
                <span style={{ color: palette.textMuted }}>[{entry.plugin}] </span>
            )}
            {entry.message}
            {entry.attrs && <Attrs attrs={entry.attrs} />}
        </li>
    );
}

function Attrs({ attrs }: { attrs: Record<string, string> }) {
    const text = Object.entries(attrs)
        .map(([k, v]) => `${k}=${v}`)
        .join(" ");
    return <span style={{ color: palette.textMuted }}> {text}</span>;
}

export function levelColor(level: string): string {
    switch (level.toLowerCase()) {
        case "error":
            return palette.danger;
        case "warn":
            return palette.warning;
        default:
            return palette.textPrimary;
    }
}

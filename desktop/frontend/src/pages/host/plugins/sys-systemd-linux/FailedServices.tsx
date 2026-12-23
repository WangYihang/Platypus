import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router-dom";

import Commands from "@/components/Commands";
import DataList from "@/components/DataList";
import Disclosure from "@/components/Disclosure";
import InlineError from "@/components/InlineError";
import RelativeTime from "@/components/RelativeTime";
import StateView from "@/components/StateView";
import { Badge } from "@/components/ui/badge";
import { type T, locale, useT, word } from "@/i18n";
import { type HostAudit, type HostService, type InventoryFinding, hostServices } from "@/lib/api";
import { findingText } from "@/lib/findingText";
import { qk } from "@/lib/queryKeys";
import { severityTone } from "@/lib/severity";
import { withWord } from "@/lib/shellWord";

import { useHostContext } from "../../HostContext";
import type { PluginUIProps } from "../registry";
import { queryLog } from "../sys-journald-linux/Logs";

const JOURNAL = "com.platypus.sys-journald-linux";
const LOG_LINES = 10;
/** On one page. */
const MOST = 200;

const SIGNALS: Record<number, string> = {
    1: "HUP", 2: "INT", 3: "QUIT", 4: "ILL", 6: "ABRT", 7: "BUS", 8: "FPE", 9: "KILL", 11: "SEGV", 13: "PIPE", 15: "TERM",
};

/** How it ended the last time, in the order of the server's own words. */
export function howItEnded(t: T, s: HostService): string {
    const { exit_code: code, signal } = s;
    if (s.active === "crashed") return word("services:result", "crashed");
    if (s.result && !["exit-code", "signal", "core-dump"].includes(s.result)) {
        const known = word("services:result", s.result, "");
        if (known) return known;
    }
    if (signal !== undefined) return t("services:end.signal", { signal: SIGNALS[signal] ? `${signal} (${SIGNALS[signal]})` : signal });
    if (code) {
        const meaning = word("services:exit", String(code), "");
        return meaning ? t("services:end.codeMeaning", { code, meaning }) : t("services:end.code", { code });
    }
    return s.result && s.result !== "success" ? word("services:result", s.result) : t("services:end.unknown");
}

// FailedServices are the services that failed or keep restarting, as of the
// last collection, the failed ones first.
export default function FailedServices({ audit, ...props }: PluginUIProps & { audit: HostAudit }) {
    const { projectID, hostID, active } = props;
    const t = useT();
    const any = audit.findings.length > 0;
    const { data, error, refetch } = useQuery({
        queryKey: [...qk.hostServices(projectID, hostID), "flagged"],
        queryFn: () => hostServices.list(projectID, hostID, { flagged: true, limit: MOST }),
        enabled: active && any,
    });
    if (!any) return <p>{t("services:none")}</p>;
    if (!data) return <StateView state="loading" error={error} onRetry={refetch} />;
    const failed = (s: HostService) => (s.flags?.[0]?.flag === "service_failed" ? 0 : 1);
    const more = data.total - data.items.length;
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-2" data-testid="failed-services">
            {data.items
                .toSorted((a, b) => failed(a) - failed(b))
                .map((s) => (
                    <Disclosure key={s.name} summary={<Summary service={s} />}>
                        <Details {...props} service={s} findings={audit.findings} />
                    </Disclosure>
                ))}
            {more > 0 && <p className="text-xs text-text-secondary">{t("services:more", { count: more })}</p>}
        </div>
    );
}

function Summary({ service: s }: { service: HostService }) {
    const t = useT();
    const since = s.looping_since_unix ?? s.changed_at_unix;
    return (
        <>
            {s.flags?.map((f) => (
                <Badge key={f.flag} tone={severityTone(f.severity)}>
                    {word("services:state", f.flag)}
                </Badge>
            ))}
            <span className="min-w-0 flex-1 basis-60 font-mono wrap-anywhere">{s.name}</span>
            <span>{howItEnded(t, s)}</span>
            {since && (
                <span className="text-xs text-text-secondary">
                    <RelativeTime value={new Date(since * 1000)} />
                </span>
            )}
        </>
    );
}

function Details({ service: s, findings, ...props }: PluginUIProps & { service: HostService; findings: HostAudit["findings"] }) {
    const t = useT();
    const id = `services.${s.flags?.[0]?.flag}`;
    const found: Partial<InventoryFinding> = findings.find((f) => f.check_id === id) ?? {};
    const { description, remediation = "" } = findingText(id, found);
    const recent = (s.recent_restarts ?? []).reduce((n, r) => n + r.count, 0);
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-4">
            <DataList
                items={[
                    ...(description ? [{ label: t("problems:detail.meaning"), value: description }] : []),
                    ...(remediation
                        ? [{ label: t("problems:detail.remedy"), value: <Commands text={withWord(remediation, "NAME", s.name)} /> }]
                        : []),
                    ...(s.restarts
                        ? [{ label: t("services:detail.restarts"), value: t("services:detail.recent", { total: s.restarts, recent }) }]
                        : []),
                    ...(s.last_good_unix ? [{ label: t("services:detail.lastGood"), value: <RelativeTime value={new Date(s.last_good_unix * 1000)} /> }] : []),
                ]}
            />
            <div className="grid gap-1.5">
                <h3 className="text-sm font-medium">{t("services:log.title")}</h3>
                <LogLines {...props} service={s} />
            </div>
        </div>
    );
}

// LogLines are the last ones of a service, read from the host when its row is
// opened. The server masks them and does not store them.
function LogLines({ service: s, projectID, agentID }: PluginUIProps & { service: HostService }) {
    const t = useT();
    const { live, installed } = useHostContext();
    // Only systemd says whether a unit is loaded.
    const journal = !!s.load;
    const readable = journal && live && (!installed || installed.has(JOURNAL));
    const asked = { unit: s.name, lines: LOG_LINES };
    const { data, error, refetch } = useQuery({
        queryKey: ["plugin-rpc", projectID, agentID, JOURNAL, "query", asked],
        queryFn: () => queryLog({ projectID, agentID, pluginID: JOURNAL }, asked),
        enabled: readable,
        retry: false,
    });
    const note = (text: string) => <p className="text-sm text-text-secondary">{text}</p>;
    if (!journal) return note(t("services:log.openrc"));
    if (!live) return note(t("services:log.offline"));
    if (!readable) return note(t("services:log.noPlugin"));
    if (error) {
        // journalctl's own words.
        if (/insufficient permissions/i.test(error.message)) return note(t("services:log.needsRoot"));
        return <InlineError error={error} onRetry={refetch} />;
    }
    if (!data) return note("…");
    if (data.entries.length === 0) return note(t("services:log.empty"));
    const lines = data.entries.toSorted((a, b) => (a.timestampUs ?? 0) - (b.timestampUs ?? 0));
    return (
        <>
            <ul className="grid gap-0.5 rounded-md border p-2 font-mono text-xs wrap-anywhere">
                {lines.map((e, i) => (
                    <li key={e.cursor ?? i}>
                        <span className="text-text-secondary">{e.timestampUs ? new Date(e.timestampUs / 1000).toLocaleString(locale()) : ""}</span>{" "}
                        {e.message}
                    </li>
                ))}
            </ul>
            <Link to={`../logs?unit=${encodeURIComponent(s.name)}`} relative="path" className="text-xs underline underline-offset-2">
                {t("services:log.all")}
            </Link>
        </>
    );
}

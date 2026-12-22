import { useMemo } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { KeyRound } from "lucide-react";

import DataTable, { type CompleteColumn } from "@/components/DataTable";
import Disclosure from "@/components/Disclosure";
import InlineError from "@/components/InlineError";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import Toolbar from "@/components/Toolbar";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import {
    type HostSSHAudit,
    type SSHConfig,
    type SSHEffective,
    getHostSSHAudit,
    listAuthorizedKeys,
    refreshHostSSHAudit,
} from "@/lib/api";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { severityTone } from "@/lib/severity";
import { fromNow } from "@/lib/time";
import { FIXED_TABLE, useTableState } from "@/lib/useTableState";

import FindingText from "../../FindingText";
import type { PluginUIProps } from "../registry";
import CollectNow from "../shared/CollectNow";
import CollectionStatus from "../shared/CollectionStatus";
import HiddenValue from "../shared/HiddenValue";
import { RedactionNotice } from "../shared/InventoryNotice";
import { COMMAND_HIDDEN, SSH_KEY_COLUMNS, keyType, sshKeyID } from "./sshKeyColumns";

// SSHView is the stored SSH audit of the host (#444): what is wrong with the
// sshd setup, what is in effect, and which keys identify the host and log in.
export default function SSHView({ projectID, hostID, active }: PluginUIProps) {
    const queryClient = useQueryClient();
    const auditKey = qk.hostSSHAudit(projectID, hostID);
    const query = useQuery({
        queryKey: auditKey,
        queryFn: () => getHostSSHAudit(projectID, hostID),
        enabled: active,
    });
    const audit = query.data;
    if (!audit) {
        return <StateView state="loading" what="the SSH audit" error={query.error} onRetry={query.refetch} />;
    }
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-7">
            <div className="grid gap-3">
                <Toolbar
                    actions={
                        <CollectNow
                            projectID={projectID}
                            hostID={hostID}
                            collect={() => refreshHostSSHAudit(projectID, hostID)}
                            done={(res) => {
                                void queryClient.invalidateQueries({ queryKey: auditKey });
                                const found = Object.values(res.findings).reduce((a, b) => a + b, 0);
                                return `SSH audit done: ${found} findings, ${res.authorized_keys} authorized keys`;
                            }}
                        />
                    }
                >
                    <CollectionStatus projectID={projectID} hostID={hostID} kind="ssh_audit" active={active} />
                </Toolbar>
                <InlineError error={query.error} onRetry={query.refetch} />
                <RedactionNotice
                    redaction={audit.redaction}
                    policyMode={audit.policy_mode}
                    masked={audit.masked_values}
                    hidden="Commands and key options are hidden"
                />
                <Incomplete audit={audit} />
            </div>
            {audit.collected ? (
                <Audit audit={audit} projectID={projectID} hostID={hostID} active={active} />
            ) : (
                <StateView
                    state="empty"
                    icon={<KeyRound />}
                    title="The SSH setup was not collected yet"
                    description="It is read when the agent connects, on a schedule, and with “Collect now”. Private keys are never read."
                />
            )}
        </div>
    );
}

function Audit({ audit, ...at }: { audit: HostSSHAudit; projectID: string; hostID: string; active: boolean }) {
    const config = audit.config;
    if (config?.sshd.installed === false && !config.sshd.config_present) {
        return (
            <>
                <StateView
                    state="empty"
                    title="No SSH server on this host"
                    description="Neither sshd nor its configuration was found. Keys in home directories are listed below."
                />
                <AuthorizedKeys {...at} />
            </>
        );
    }
    return (
        <>
            <Findings audit={audit} />
            {config && <Settings config={config} />}
            {config && <HostKeys config={config} />}
            <AuthorizedKeys {...at} />
        </>
    );
}

// Incomplete says what the audit does not cover, so a gap is not taken for
// a clean result. The files that could not be read are in the collection
// status above it.
function Incomplete({ audit }: { audit: HostSSHAudit }) {
    const notes = [...(audit.incomplete_reasons ?? []), ...(audit.errors ?? [])];
    const missing = audit.missing_users ?? [];
    if (missing.length > 0) {
        const more = (audit.missing_users_total ?? 0) - missing.length;
        notes.push(`Accounts not covered in full: ${missing.join(", ")}${more > 0 ? ` and ${more} more` : ""}`);
    }
    if (notes.length === 0) return null;
    return (
        <Alert tone="warning" title="Not everything was read">
            <ul className="list-disc pl-4 text-xs">
                {notes.map((n, i) => (
                    <li key={i}>{n}</li>
                ))}
            </ul>
        </Alert>
    );
}

function Findings({ audit }: { audit: HostSSHAudit }) {
    const findings = audit.findings ?? [];
    return (
        <Section title="Findings" aside={`From ${fromNow(new Date((audit.collected_at_unix ?? 0) * 1000))}`}>
            {findings.length === 0 ? (
                <p className="text-text-secondary">
                    The checks found nothing{audit.incomplete ? " in what could be read" : ""}.
                </p>
            ) : (
                <div className="grid gap-2">
                    {findings.map((f) => (
                        <Disclosure
                            key={f.check_id}
                            summary={
                                <>
                                    <Badge tone={severityTone(f.severity)}>{f.severity}</Badge>
                                    <span className="min-w-0 flex-1 basis-60 font-medium">{f.title}</span>
                                    {f.confidence !== "high" && (
                                        <span
                                            className="text-xs text-text-muted"
                                            title={
                                                f.confidence === "medium"
                                                    ? "Worked out from the configuration files"
                                                    : "The value is an assumed default"
                                            }
                                        >
                                            {f.confidence} confidence
                                        </span>
                                    )}
                                </>
                            }
                        >
                            <FindingText finding={f} />
                        </Disclosure>
                    ))}
                </div>
            )}
        </Section>
    );
}

const EFFECTIVE_SOURCE: Record<SSHEffective["source"], string> = {
    sshd: "As sshd reports it",
    derived: "Worked out from the files, without the algorithm lists",
    none: "Not known",
};

type Setting = NonNullable<SSHEffective["settings"]>[number] & {
    /** The value for root, where it is another. */
    root?: string;
};

const ORIGIN: Record<Setting["origin"], string> = { sshd: "sshd", config: "Configuration", default: "Default" };

const SETTINGS: readonly CompleteColumn<Setting>[] = [
    {
        id: "setting",
        header: "Setting",
        primary: true,
        search: (s) => s.keyword,
        cell: (s) => <span className="font-mono">{s.keyword}</span>,
    },
    {
        id: "value",
        header: "Value",
        phone: "below",
        className: "whitespace-normal text-text-secondary",
        search: (s) => s.value,
        cell: (s) => <HiddenValue value={s.value} why={COMMAND_HIDDEN} />,
    },
    {
        id: "origin",
        header: "Set by",
        phone: "beside",
        className: "text-text-secondary",
        search: (s) => ORIGIN[s.origin],
        cell: (s) => ORIGIN[s.origin],
    },
];

const WITH_ROOT: readonly CompleteColumn<Setting>[] = [
    ...SETTINGS.slice(0, 2),
    {
        id: "root",
        header: "For root",
        className: "whitespace-normal text-text-secondary",
        search: (s) => s.root,
        cell: (s) => (s.root === undefined ? "Same" : <HiddenValue value={s.root} why={COMMAND_HIDDEN} />),
    },
    SETTINGS[2],
];

const NO_FILTERS = [] as const;

function Settings({ config }: { config: SSHConfig }) {
    const state = useTableState(NO_FILTERS);
    const rows = useMemo((): Setting[] => {
        const root = new Map((config.effective_root.settings ?? []).map((s) => [s.keyword, s.value]));
        return (config.effective.settings ?? []).map((s) => {
            const other = root.get(s.keyword);
            return { ...s, root: other === s.value ? undefined : other };
        });
    }, [config]);
    return (
        <Section
            title="Effective settings"
            aside={[config.sshd.version, EFFECTIVE_SOURCE[config.effective.source]].filter(Boolean).join(" · ")}
        >
            <DataTable<Setting>
                mode="complete"
                id="ssh-settings"
                noun="setting"
                state={state}
                columns={rows.some((s) => s.root !== undefined) ? WITH_ROOT : SETTINGS}
                rows={rows}
                rowID={(s) => `${s.keyword} ${s.value}`}
                search="Search settings"
                empty={<StateView state="empty" title="The settings in effect could not be told" />}
            />
        </Section>
    );
}

type HostKey = NonNullable<SSHConfig["host_keys"]>[number];

const HOST_KEYS: readonly CompleteColumn<HostKey>[] = [
    { id: "type", header: "Type", primary: true, cell: (k) => keyType(k.type, k.bits) },
    {
        id: "fingerprint",
        header: "Fingerprint",
        phone: "below",
        className: "font-mono wrap-anywhere text-text-secondary",
        cell: (k) => k.fingerprint,
    },
    { id: "file", header: "File", className: "font-mono text-text-secondary", cell: (k) => k.path },
];

function HostKeys({ config }: { config: SSHConfig }) {
    return (
        <Section title="Host keys">
            <DataTable<HostKey>
                mode="complete"
                id="ssh-host-keys"
                noun="key"
                state={FIXED_TABLE}
                columns={HOST_KEYS}
                rows={config.host_keys ?? []}
                rowID={(k) => k.path}
                empty={<StateView state="empty" title="No public host key was found" />}
            />
        </Section>
    );
}

function AuthorizedKeys({ projectID, hostID, active }: { projectID: string; hostID: string; active: boolean }) {
    const keys = usePagedList(
        // Below the audit's key, so collecting reloads both.
        [...qk.hostSSHAudit(projectID, hostID), "authorized"],
        (cursor) => listAuthorizedKeys(projectID, hostID, cursor),
        { enabled: active },
    );
    return (
        <Section title="Authorized keys">
            <DataTable
                mode="server"
                id="ssh-authorized-keys"
                noun="authorized key"
                state={FIXED_TABLE}
                columns={SSH_KEY_COLUMNS}
                page={keys}
                rowID={sshKeyID}
                empty={<StateView state="empty" title="No account has an authorized key" />}
            />
        </Section>
    );
}

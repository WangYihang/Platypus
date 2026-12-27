import { useMemo } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { KeyRound } from "lucide-react";

import DataTable, { type CompleteColumn } from "@/components/DataTable";
import InlineError from "@/components/InlineError";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import Toolbar from "@/components/Toolbar";
import {
    type HostSSHAudit,
    type SSHConfig,
    type SSHEffective,
    getHostSSHAudit,
    listAuthorizedKeys,
    refreshHostSSHAudit,
} from "@/lib/api";
import { counted } from "@/lib/nouns";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { FIXED_TABLE, useTableState } from "@/lib/useTableState";

import type { PluginUIProps } from "../registry";
import AuditFindings, { NotCovered } from "../shared/AuditFindings";
import CollectNow from "../shared/CollectNow";
import CollectionStatus from "../shared/CollectionStatus";
import HiddenValue from "../shared/HiddenValue";
import { RedactionNotice } from "../shared/InventoryNotice";
import { keyType, sshKeyColumns, sshKeyID } from "./sshKeyColumns";
import { type T, useT, word } from "@/i18n";

// SSHView is the stored SSH audit of the host (#444): what is wrong with the
// sshd setup, what is in effect, and which keys identify the host and log in.
export default function SSHView({ projectID, hostID, active }: PluginUIProps) {
    const t = useT();
    const queryClient = useQueryClient();
    const auditKey = qk.hostSSHAudit(projectID, hostID);
    const query = useQuery({
        queryKey: auditKey,
        queryFn: () => getHostSSHAudit(projectID, hostID),
        enabled: active,
    });
    const audit = query.data;
    if (!audit) {
        return <StateView state="loading" what={t("collected:ssh.what")} error={query.error} onRetry={query.refetch} />;
    }
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-7">
            <div className="grid gap-3">
                <Toolbar
                    actions={
                        <CollectNow
                            projectID={projectID}
                            hostID={hostID}
                            read="ssh_audit"
                            collect={() => refreshHostSSHAudit(projectID, hostID)}
                            reload={() => void queryClient.invalidateQueries({ queryKey: auditKey })}
                            said={(res) => {
                                const found = Object.values(res.findings).reduce((a, b) => a + b, 0);
                                return t("collected:ssh.done", {
                                    findings: counted(t, "finding", found),
                                    keys: counted(t, "authorized key", res.authorized_keys),
                                });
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
                    hidden={t("collected:ssh.hidden")}
                />
                <NotCovered notes={notCovered(audit, t)} />
            </div>
            {audit.collected ? (
                <Audit audit={audit} projectID={projectID} hostID={hostID} active={active} />
            ) : (
                <StateView
                    state="empty"
                    icon={<KeyRound />}
                    title={t("collected:ssh.notYet")}
                    description={t("collected:ssh.notYetWhy")}
                />
            )}
        </div>
    );
}

function Audit({ audit, ...at }: { audit: HostSSHAudit; projectID: string; hostID: string; active: boolean }) {
    const t = useT();
    const config = audit.config;
    if (config?.sshd.installed === false && !config.sshd.config_present) {
        return (
            <>
                <StateView
                    state="empty"
                    title={t("collected:ssh.noServer")}
                    description={t("collected:ssh.noServerWhy")}
                />
                <AuthorizedKeys {...at} />
            </>
        );
    }
    return (
        <>
            <AuditFindings audit={audit} />
            {config && <Settings config={config} />}
            {config && <HostKeys config={config} />}
            <AuthorizedKeys {...at} />
        </>
    );
}

function notCovered(audit: HostSSHAudit, t: T): string[] {
    const notes = [...(audit.incomplete_reasons ?? []), ...(audit.errors ?? [])];
    const missing = audit.missing_users ?? [];
    if (missing.length > 0) {
        const more = (audit.missing_users_total ?? 0) - missing.length;
        notes.push(t(more > 0 ? "collected:ssh.missingUsersMore" : "collected:ssh.missingUsers", { users: missing.join(t("collected:separator")), n: more }));
    }
    return notes;
}


type Setting = NonNullable<SSHEffective["settings"]>[number] & {
    /** The value for root, where it is another. */
    root?: string;
};

const originOf = (s: Setting) => word("collected:ssh.origins", s.origin);

const settingColumns = (t: T): CompleteColumn<Setting>[] => [
    {
        id: "setting",
        header: t("collected:ssh.setting"),
        primary: true,
        search: (s) => s.keyword,
        cell: (s) => <span className="font-mono">{s.keyword}</span>,
    },
    {
        id: "value",
        header: t("collected:ssh.value"),
        phone: "below",
        className: "whitespace-normal text-text-secondary",
        search: (s) => s.value,
        cell: (s) => <HiddenValue value={s.value} />,
    },
    {
        id: "origin",
        header: t("collected:ssh.setBy"),
        phone: "beside",
        className: "text-text-secondary",
        search: originOf,
        cell: originOf,
    },
];

const rootColumn = (t: T): CompleteColumn<Setting> => ({
    id: "root",
    header: t("collected:ssh.forRoot"),
    className: "whitespace-normal text-text-secondary",
    search: (s) => s.root,
    cell: (s) => (s.root === undefined ? t("collected:ssh.same") : <HiddenValue value={s.root} />),
});

const NO_FILTERS = [] as const;

function Settings({ config }: { config: SSHConfig }) {
    const t = useT();
    const state = useTableState(NO_FILTERS);
    const rows = useMemo((): Setting[] => {
        const root = new Map((config.effective_root.settings ?? []).map((s) => [s.keyword, s.value]));
        return (config.effective.settings ?? []).map((s) => {
            const other = root.get(s.keyword);
            return { ...s, root: other === s.value ? undefined : other };
        });
    }, [config]);
    const withRoot = rows.some((s) => s.root !== undefined);
    const columns = useMemo(() => settingColumns(t).toSpliced(2, 0, ...(withRoot ? [rootColumn(t)] : [])), [t, withRoot]);
    return (
        <Section
            title={t("collected:ssh.settings")}
            aside={[config.sshd.version, word("collected:ssh.effective", config.effective.source)].filter(Boolean).join(" · ")}
        >
            <DataTable<Setting>
                mode="complete"
                id="ssh-settings"
                noun="setting"
                state={state}
                columns={columns}
                rows={rows}
                rowID={(s) => `${s.keyword} ${s.value}`}
                search={t("collected:ssh.search")}
                empty={<StateView state="empty" title={t("collected:ssh.noSettings")} />}
            />
        </Section>
    );
}

type HostKey = NonNullable<SSHConfig["host_keys"]>[number];

const hostKeyColumns = (t: T): readonly CompleteColumn<HostKey>[] => [
    { id: "type", header: t("collected:facts.type"), primary: true, cell: (k) => keyType(k.type, k.bits) },
    {
        id: "fingerprint",
        header: t("collected:ssh.fingerprint"),
        phone: "below",
        className: "font-mono wrap-anywhere text-text-secondary",
        cell: (k) => k.fingerprint,
    },
    { id: "file", header: t("collected:facts.file"), className: "font-mono text-text-secondary", cell: (k) => k.path },
];

function HostKeys({ config }: { config: SSHConfig }) {
    const t = useT();
    const columns = useMemo(() => hostKeyColumns(t), [t]);
    return (
        <Section title={t("collected:ssh.hostKeys")}>
            <DataTable<HostKey>
                mode="complete"
                id="ssh-host-keys"
                noun="key"
                state={FIXED_TABLE}
                columns={columns}
                rows={config.host_keys ?? []}
                rowID={(k) => k.path}
                empty={<StateView state="empty" title={t("collected:ssh.noHostKeys")} />}
            />
        </Section>
    );
}

function AuthorizedKeys({ projectID, hostID, active }: { projectID: string; hostID: string; active: boolean }) {
    const t = useT();
    const columns = useMemo(() => sshKeyColumns(t), [t]);
    const keys = usePagedList(
        // Below the audit's key, so collecting reloads both.
        [...qk.hostSSHAudit(projectID, hostID), "authorized"],
        (cursor) => listAuthorizedKeys(projectID, hostID, cursor),
        { enabled: active },
    );
    return (
        <Section title={t("collected:ssh.authorizedKeys")}>
            <DataTable
                mode="server"
                id="ssh-authorized-keys"
                noun="authorized key"
                state={FIXED_TABLE}
                columns={columns}
                page={keys}
                rowID={sshKeyID}
                empty={<StateView state="empty" title={t("collected:ssh.noAuthorizedKeys")} />}
            />
        </Section>
    );
}

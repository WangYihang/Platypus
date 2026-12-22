import { useQuery, useQueryClient } from "@tanstack/react-query";
import { KeyRound } from "lucide-react";

import Card from "@/components/Card";
import Disclosure from "@/components/Disclosure";
import InlineError from "@/components/InlineError";
import LoadMoreButton from "@/components/LoadMoreButton";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import Toolbar from "@/components/Toolbar";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import {
    Table,
    TableBody,
    TableCell,
    TableHead,
    TableHeader,
    TableRow,
} from "@/components/ui/table";
import {
    type HostSSHAudit,
    type SSHConfig,
    type SSHEffective,
    type SSHKey,
    getHostSSHAudit,
    listAuthorizedKeys,
    refreshHostSSHAudit,
} from "@/lib/api";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { severityTone } from "@/lib/severity";
import { fromNow } from "@/lib/time";

import FindingText from "../../FindingText";
import type { PluginUIProps } from "../registry";
import CollectNow from "../shared/CollectNow";
import CollectionStatus from "../shared/CollectionStatus";
import HiddenValue from "../shared/HiddenValue";
import { RedactionNotice } from "../shared/InventoryNotice";

const COMMAND_HIDDEN = "This may hold a secret. Seeing it needs inventory:secrets";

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

function Settings({ config }: { config: SSHConfig }) {
    const settings = config.effective.settings ?? [];
    const root = new Map((config.effective_root.settings ?? []).map((s) => [s.keyword, s.value]));
    const differs = settings.some((s) => root.has(s.keyword) && root.get(s.keyword) !== s.value);
    return (
        <Section
            title="Effective settings"
            aside={[config.sshd.version, EFFECTIVE_SOURCE[config.effective.source]].filter(Boolean).join(" · ")}
        >
            {settings.length === 0 ? (
                <p className="text-text-secondary">The settings in effect could not be told.</p>
            ) : (
                <Card flush className="max-h-120 overflow-auto">
                    <Table>
                        <TableHeader>
                            <TableRow>
                                <TableHead>Setting</TableHead>
                                <TableHead>Value</TableHead>
                                {differs && <TableHead>For root</TableHead>}
                                <TableHead>Set by</TableHead>
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            {settings.map((s, i) => (
                                <TableRow key={`${s.keyword}-${i}`}>
                                    <TableCell className="font-mono">{s.keyword}</TableCell>
                                    <TableCell className="whitespace-normal text-text-secondary">
                                        <HiddenValue value={s.value} why={COMMAND_HIDDEN} />
                                    </TableCell>
                                    {differs && (
                                        <TableCell className="whitespace-normal text-text-secondary">
                                            {root.has(s.keyword) && root.get(s.keyword) !== s.value ? (
                                                <HiddenValue value={root.get(s.keyword) ?? ""} why={COMMAND_HIDDEN} />
                                            ) : (
                                                "Same"
                                            )}
                                        </TableCell>
                                    )}
                                    <TableCell className="text-text-secondary">
                                        {{ sshd: "sshd", config: "Configuration", default: "Default" }[s.origin]}
                                    </TableCell>
                                </TableRow>
                            ))}
                        </TableBody>
                    </Table>
                </Card>
            )}
        </Section>
    );
}

const keyType = (type: string, bits?: number | null) => (bits ? `${type}, ${bits} bits` : type);

function HostKeys({ config }: { config: SSHConfig }) {
    const keys = config.host_keys ?? [];
    return (
        <Section title="Host keys">
            {keys.length === 0 ? (
                <p className="text-text-secondary">No public host key was found.</p>
            ) : (
                <Card flush>
                    <Table>
                        <TableHeader>
                            <TableRow>
                                <TableHead>Type</TableHead>
                                <TableHead>Fingerprint</TableHead>
                                <TableHead>File</TableHead>
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            {keys.map((k) => (
                                <TableRow key={k.path}>
                                    <TableCell>{keyType(k.type, k.bits)}</TableCell>
                                    <TableCell className="font-mono text-text-secondary">{k.fingerprint}</TableCell>
                                    <TableCell className="font-mono text-text-secondary">{k.path}</TableCell>
                                </TableRow>
                            ))}
                        </TableBody>
                    </Table>
                </Card>
            )}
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
            {!keys.items ? (
                <StateView state="loading" what="the authorized keys" error={keys.error} onRetry={keys.refetch} />
            ) : keys.items.length === 0 ? (
                <p className="text-text-secondary">No account has an authorized key.</p>
            ) : (
                <>
                    <Card flush data-testid="ssh-authorized-keys">
                        <Table>
                            <TableHeader>
                                <TableRow>
                                    <TableHead>User</TableHead>
                                    <TableHead>Key</TableHead>
                                    <TableHead>Comment</TableHead>
                                    <TableHead>Options</TableHead>
                                    <TableHead>Last login</TableHead>
                                </TableRow>
                            </TableHeader>
                            <TableBody>
                                {keys.items.map((k) => (
                                    <TableRow key={`${k.user}:${k.path}:${k.line}`}>
                                        <TableCell className="font-mono">{k.user}</TableCell>
                                        <TableCell title={`${k.path}, line ${k.line}`}>
                                            <div>{keyType(k.key_type, k.bits)}</div>
                                            <div className="font-mono text-xs text-text-muted">{k.fingerprint}</div>
                                        </TableCell>
                                        <TableCell className="text-text-secondary">{k.comment || "None"}</TableCell>
                                        <TableCell className="min-w-40 text-xs whitespace-normal text-text-secondary">
                                            <Options options={k.options ?? []} />
                                        </TableCell>
                                        <TableCell className="text-text-secondary">
                                            <LastLogin use={k.last_login} />
                                        </TableCell>
                                    </TableRow>
                                ))}
                            </TableBody>
                        </Table>
                    </Card>
                    {keys.hasMore && <LoadMoreButton loading={keys.loadingMore} onClick={keys.loadMore} />}
                </>
            )}
        </Section>
    );
}

function Options({ options }: { options: NonNullable<SSHKey["options"]> }) {
    if (options.length === 0) return "None";
    return (
        <ul className="grid gap-1">
            {options.map((o, i) => (
                <li key={`${o.name}-${i}`} className="flex flex-wrap items-center gap-1">
                    <span className="font-mono">{o.value === undefined ? o.name : `${o.name}=`}</span>
                    {o.value !== undefined && <HiddenValue value={o.value} why={COMMAND_HIDDEN} />}
                    {!o.known && <Badge tone="warning">unknown to sshd</Badge>}
                </li>
            ))}
        </ul>
    );
}

function LastLogin({ use }: { use: SSHKey["last_login"] }) {
    if (!use) {
        return (
            <Badge title="When a key was used comes from the login timeline, which needs inventory:history">Hidden</Badge>
        );
    }
    const at = (us: number) => fromNow(new Date(us / 1000));
    if (use.host_us) return at(use.host_us);
    if (use.project_us) return `${at(use.project_us)}, on another host`;
    return <span title="No stored login used this key. See on Logins since when they are complete.">Not seen</span>;
}

import type { ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { CircleDot, CircleOff } from "lucide-react";
import { Link } from "react-router-dom";

import CopyBlock from "@/components/CopyBlock";
import DataTable, { type CompleteColumn } from "@/components/DataTable";
import Mono from "@/components/Mono";
import RelativeTime from "@/components/RelativeTime";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { type T, useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import { useCurrentProject } from "@/layout/ProjectShell";
import { projectHref } from "@/layout/nav";
import { type ActivityItem, type SSHPolicy, getSSHPolicy, listProjectActivities } from "@/lib/api";
import { sshCommand, sshSetupCommand } from "@/lib/clientSetup";
import { hostName } from "@/lib/hostName";
import { qk } from "@/lib/queryKeys";
import { FIXED_TABLE } from "@/lib/useTableState";
import ActorName from "@/pages/activities/ActorName";
import { formatDuration } from "@/pages/activities/format";

import { useHostContext } from "./HostContext";
import type { PluginUIProps } from "./plugins/registry";

// SSHToolsTab says how to use one's own ssh, scp and editors with the host,
// and shows what was done so (#669).
export default function SSHToolsTab({ projectID, agentID, active }: PluginUIProps) {
    const t = useT();
    const { host, access } = useHostContext();
    const policy = useQuery({
        queryKey: qk.sshPolicy(projectID),
        queryFn: () => getSSHPolicy(projectID),
        enabled: active,
    });
    if (!policy.data) return <StateView state="loading" error={policy.error} onRetry={policy.refetch} />;
    return (
        <div className="grid gap-8">
            <Section title={t("sshTools:use.title")}>
                {policy.data.enabled && host.serves_ssh ? <Use policy={policy.data} /> : <Off policy={policy.data} />}
            </Section>
            {access.can("activity:read") && <Recent projectID={projectID} agentID={agentID} poll={active} />}
        </div>
    );
}

// Off says what keeps ssh from working, and who can change it.
function Off({ policy }: { policy: SSHPolicy }) {
    const t = useT();
    const project = useCurrentProject();
    if (policy.enabled) return <Alert tone="warning">{t("sshTools:use.agent")}</Alert>;
    return (
        <Alert
            tone="warning"
            action={
                <Button asChild size="sm" variant="outline">
                    <Link to={projectHref(project.slug, "settings/ssh-tools")}>{t("sshTools:use.settings")}</Link>
                </Button>
            }
        >
            {t("sshTools:use.projectOff")}
        </Alert>
    );
}

function Use({ policy }: { policy: SSHPolicy }) {
    const t = useT();
    const project = useCurrentProject();
    const { host } = useHostContext();
    const name = hostName(host);
    const command = sshCommand(name);
    const link = "underline underline-offset-2";
    return (
        <div className="grid max-w-240 gap-4">
            <p className="text-sm text-text-secondary">{t("sshTools:use.what")}</p>
            {command ? (
                <ol className="grid gap-4 md:grid-cols-2">
                    <Step title={t("sshTools:use.stepSetup")}>
                        <CopyBlock text={sshSetupCommand(project.slug)} />
                        <p className="text-xs text-text-muted">
                            <Trans k="sshTools:use.signIn" parts={{ cli: <Link to="/account/cli" className={link} /> }} />
                        </p>
                    </Step>
                    <Step title={t("sshTools:use.stepConnect")}>
                        <CopyBlock text={command} />
                        <p className="text-xs text-text-muted">{t(host.forwards_ports ? "sshTools:use.also" : "sshTools:use.alsoNoPorts", { host: name })}</p>
                    </Step>
                </ol>
            ) : (
                <Alert tone="warning">{t("sshTools:use.name", { host: name })}</Alert>
            )}
            <Alert icon={policy.recorded ? <CircleDot className="text-danger" /> : <CircleOff className="text-warning" />}>
                {t(policy.recorded ? "sshTools:use.recorded" : "sshTools:use.notRecorded")}
            </Alert>
        </div>
    );
}

function Step({ title, children }: { title: string; children: ReactNode }) {
    return (
        <li className="grid min-w-0 content-start gap-2 text-sm">
            <span className="font-medium">{title}</span>
            {children}
        </li>
    );
}

const POLL_MS = 10_000;
const SHOWN = 20;

function Recent({ projectID, agentID, poll }: { projectID: string; agentID: string; poll: boolean }) {
    const t = useT();
    const query = {
        action: ["ssh.open", "ssh.shell", "ssh.command", "ssh.files", "ssh.connect", "ssh.close"],
        targetType: "agent",
        targetId: agentID,
        limit: SHOWN,
    };
    const { data, error, refetch } = useQuery({
        queryKey: qk.activities(projectID, query),
        queryFn: () => listProjectActivities(projectID, query),
        refetchInterval: poll && POLL_MS,
        enabled: poll && !!agentID,
    });
    return (
        <Section title={t("sshTools:recent.title")}>
            <DataTable<ActivityItem>
                mode="complete"
                id="ssh-tools"
                noun="event"
                state={FIXED_TABLE}
                columns={recentColumns(t)}
                rows={data?.items}
                error={error}
                refetch={refetch}
                rowID={(row) => String(row.id)}
                empty={<StateView state="empty" title={t("sshTools:recent.none")} />}
            />
        </Section>
    );
}

const metaOf = ({ meta }: ActivityItem) => (typeof meta === "object" ? meta : {});
const word = (v: unknown) => (typeof v === "string" ? v : "");

const recentColumns = (t: T): CompleteColumn<ActivityItem>[] => [
    { id: "what", header: t("sshTools:recent.what"), primary: true, cell: (it) => <What item={it} /> },
    { id: "who", header: t("sshTools:recent.who"), phone: "left", cell: (it) => <ActorName item={it} /> },
    { id: "host_user", header: t("sshTools:recent.hostUser"), phone: "left", cell: (it) => (word(metaOf(it).host_user) ? <Mono>{word(metaOf(it).host_user)}</Mono> : "—") },
    { id: "at", header: t("sshTools:recent.at"), phone: "right", cell: (it) => <RelativeTime value={it.at} /> },
];

/** Why there was no connection, by the code that the server gives. Another
 *  reason is shown as it is. */
const REFUSED = {
    conflict: "sshTools:recent.why.off",
    needs_agent_upgrade: "sshTools:recent.why.agent",
    invalid_argument: "sshTools:recent.why.user",
    host_user: "sshTools:recent.why.hostUser",
    forbidden: "sshTools:recent.why.denied",
} as const;
const refusalOf = (item: ActivityItem) => {
    if (item.action !== "ssh.open" || item.outcome === "success") return undefined;
    const code = word(metaOf(item).refused) || (item.outcome === "denied" ? "forbidden" : "");
    return code in REFUSED ? REFUSED[code as keyof typeof REFUSED] : undefined;
};

/** What was done, and why not if it was refused. */
function What({ item }: { item: ActivityItem }) {
    const t = useT();
    const meta = metaOf(item);
    const refusal = refusalOf(item);
    return (
        <span className="grid min-w-0 gap-0.5 font-normal">
            <span className="wrap-anywhere">
                <Done item={item} />
                {item.outcome === "success" && typeof meta.recorded === "boolean" && (
                    <span className="text-text-secondary">{t(meta.recorded ? "sshTools:recent.recorded" : "sshTools:recent.notRecorded")}</span>
                )}
            </span>
            {item.outcome !== "success" && <span className="text-xs text-danger">{refusal ? t(refusal) : item.error || t("sshTools:recent.failed")}</span>}
        </span>
    );
}

function Done({ item }: { item: ActivityItem }) {
    const t = useT();
    const meta = metaOf(item);
    const code = <Mono />;
    switch (item.action) {
        case "ssh.shell":
            return t("sshTools:recent.shell");
        case "ssh.command":
            return <Trans k="sshTools:recent.command" values={{ command: word(meta.command) }} parts={{ code }} />;
        case "ssh.files":
            return t("sshTools:recent.files");
        case "ssh.connect":
            return <Trans k="sshTools:recent.connect" values={{ target: word(meta.target) }} parts={{ code }} />;
        case "ssh.close":
            return t("sshTools:recent.close", { time: formatDuration(item.duration_ms ?? 0) });
        default:
            if (item.outcome === "success") return t("sshTools:recent.open");
            return t(refusalOf(item) ? "sshTools:recent.refused" : "sshTools:recent.notOpen");
    }
}

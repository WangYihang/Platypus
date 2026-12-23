import { type ReactNode, useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router-dom";

import CertificateDownload from "@/components/CertificateDownload";
import CopyBlock from "@/components/CopyBlock";
import Field from "@/components/Field";
import InlineError from "@/components/InlineError";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import ViewTabs from "@/components/ViewTabs";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import { useCurrentProject } from "@/layout/ProjectShell";
import { projectHref } from "@/layout/nav";
import {
    type MCPInfo,
    type NewTunnel,
    type TunnelMode,
    type TunnelPolicy,
    getMCPInfo,
    getServerInfo,
    getTunnelPolicy,
    openTunnel,
} from "@/lib/api";
import { CA_FILE, addressForClients } from "@/lib/clientSetup";
import { qk } from "@/lib/queryKeys";
import OpenTunnels, { useTunnels } from "@/tunnels/OpenTunnels";
import { forwardCommand, forwardFlag, isPort, parseTarget, usualPort } from "@/tunnels/command";

import { HostActionButton, useHostContext } from "./HostContext";
import type { PluginUIProps } from "./plugins/registry";

// PortForwardingTab opens tunnels through the host with platypus-cli, and
// shows the open ones (#491).
export default function PortForwardingTab({ projectID, hostID, active }: PluginUIProps) {
    const t = useT();
    const policy = useQuery({
        queryKey: qk.tunnelPolicy(projectID),
        queryFn: () => getTunnelPolicy(projectID),
        enabled: active,
    });
    // It also knows the server's address and certificate.
    const setup = useQuery({ queryKey: qk.mcpInfo(), queryFn: getMCPInfo, enabled: active });
    const { host } = useHostContext();
    if (!policy.data || !setup.data) {
        const failed = policy.error ? policy : setup;
        return <StateView state="loading" error={failed.error} onRetry={failed.refetch} />;
    }
    return (
        <div className="grid gap-8">
            <Section title={t("tunnels:open.title")}>
                <div className="grid max-w-180 gap-4">
                    <Off policy={policy.data} />
                    {policy.data.server_enabled && policy.data.enabled && host.forwards_ports && (
                        <OpenForm projectID={projectID} hostID={hostID} policy={policy.data} setup={setup.data} />
                    )}
                </div>
            </Section>
            <OpenTunnels hostID={hostID} poll={active} />
        </div>
    );
}

// Off says what keeps a tunnel from working, and who can change it.
function Off({ policy }: { policy: TunnelPolicy }) {
    const t = useT();
    const project = useCurrentProject();
    const { host } = useHostContext();
    if (!host.forwards_ports) return <Alert tone="warning">{t("tunnels:open.agent")}</Alert>;
    if (!policy.server_enabled) return <Alert tone="warning">{t("tunnels:policy.serverOff")}</Alert>;
    if (policy.enabled && policy.targets.length > 0) return null;
    return (
        <Alert
            tone="warning"
            action={
                <Button asChild size="sm" variant="outline">
                    <Link to={projectHref(project.slug, "settings/port-forwarding")}>{t("tunnels:open.settings")}</Link>
                </Button>
            }
        >
            {t(policy.enabled ? "tunnels:open.allowedNone" : "tunnels:open.projectOff")}
        </Alert>
    );
}

interface FormProps {
    projectID: string;
    hostID: string;
    policy: TunnelPolicy;
    setup: MCPInfo;
}

function OpenForm({ projectID, hostID, policy, setup }: FormProps) {
    const t = useT();
    const [mode, setMode] = useState<TunnelMode>("ports");
    const [target, setTarget] = useState("");
    const [port, setPort] = useState("");

    const parsed = parseTarget(target);
    const usual = usualPort(mode, parsed);
    const flag = forwardFlag(mode, parsed, port.trim() || usual);
    return (
        <>
            <p className="text-sm text-text-secondary">{t("tunnels:open.what")}</p>
            <ViewTabs
                value={mode}
                onChange={(next) => {
                    setMode(next);
                    setPort("");
                }}
                options={[
                    { value: "ports", label: t("tunnels:open.ports") },
                    { value: "socks", label: t("tunnels:open.socks") },
                ]}
            />
            <div className="grid items-start gap-4 sm:grid-cols-[1fr_12rem]">
                {mode === "ports" && (
                    <Field
                        label={t("tunnels:open.target")}
                        hint={t("tunnels:open.targetHint")}
                        error={target.trim() && !parsed && t("tunnels:open.targetError")}
                    >
                        <Input
                            className="font-mono text-xs"
                            value={target}
                            placeholder="db.internal:5432"
                            autoComplete="off"
                            spellCheck={false}
                            onChange={(e) => setTarget(e.target.value)}
                        />
                    </Field>
                )}
                <Field label={t("tunnels:open.port")} error={port.trim() && !isPort(port.trim()) && t("tunnels:open.portError")}>
                    <Input
                        className="font-mono text-xs"
                        inputMode="numeric"
                        value={port}
                        placeholder={usual}
                        onChange={(e) => setPort(e.target.value)}
                    />
                </Field>
            </div>
            <Allowed policy={policy} />
            <p className="text-xs text-text-muted">{t(mode === "socks" ? "tunnels:open.socksNote" : "tunnels:open.portsNote")}</p>
            {flag && (
                <ol className="grid gap-4">
                    <Step title={t("tunnels:open.stepRun")}>
                        <Run flag={flag} setup={setup} />
                    </Step>
                    <Step title={t("tunnels:open.stepCode")}>
                        <Code key={mode} projectID={projectID} hostID={hostID} mode={mode} />
                    </Step>
                </ol>
            )}
            <p className="text-xs text-text-muted">{t("tunnels:open.ends")}</p>
        </>
    );
}

function Allowed({ policy }: { policy: TunnelPolicy }) {
    if (policy.targets.length === 0) return null;
    return (
        <p className="text-xs text-text-muted">
            <Trans
                k="tunnels:open.allowed"
                values={{ targets: policy.targets.map((entry) => entry.target).join(" · ") }}
                parts={{ targets: <span className="font-mono break-words" /> }}
            />
        </p>
    );
}

function Step({ title, children }: { title: string; children: ReactNode }) {
    return (
        <li className="grid gap-2 text-sm">
            <span className="font-medium">{title}</span>
            {children}
        </li>
    );
}

function Run({ flag, setup }: { flag: string; setup: MCPInfo }) {
    const t = useT();
    const server = useQuery({ queryKey: qk.serverInfo(), queryFn: getServerInfo });
    const repo = server.data?.git_repo || "WangYihang/Platypus";
    return (
        <>
            <a
                className="w-fit text-xs underline underline-offset-2"
                href={`https://github.com/${repo}/releases`}
                target="_blank"
                rel="noopener noreferrer"
            >
                {t("tunnels:open.download")}
            </a>
            {setup.ca_pem && (
                <>
                    <span className="text-text-secondary">{t("tunnels:open.certificate")}</span>
                    <CertificateDownload pem={setup.ca_pem} />
                </>
            )}
            <CopyBlock text={forwardCommand(flag, addressForClients(setup), setup.ca_pem && CA_FILE)} />
        </>
    );
}

// How long the server takes a code. Its own expires_at is by its clock,
// which may differ from the browser's.
const CODE_SECONDS = 60;
// Soon enough to say that the command got through.
const CODE_POLL_MS = 2000;

// Code gets a one-time code and follows what becomes of it.
function Code({ projectID, hostID, mode }: { projectID: string; hostID: string; mode: TunnelMode }) {
    const t = useT();
    const [issued, setIssued] = useState<NewTunnel | null>(null);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<unknown>(null);
    const left = useSecondsLeft(issued);
    const { data: tunnels } = useTunnels(projectID, left > 0 && CODE_POLL_MS);

    async function get() {
        setBusy(true);
        setError(null);
        try {
            setIssued(await openTunnel(projectID, hostID, mode));
        } catch (e) {
            setIssued(null);
            setError(e);
        } finally {
            setBusy(false);
        }
    }

    const connected = !!issued && !!tunnels?.some((row) => row.id === issued.id);
    const waiting = !connected && left > 0;
    return (
        <>
            {connected && <Alert tone="success">{t("tunnels:open.connected")}</Alert>}
            {issued && waiting && (
                <div data-testid="tunnel-code">
                    <CopyBlock text={`${issued.id}.${issued.code}`} />
                </div>
            )}
            {issued && !connected && (
                <span className="text-xs text-text-muted">
                    {waiting ? t("tunnels:open.codeLeft", { seconds: left }) : t("tunnels:open.codeOver")}
                </span>
            )}
            <InlineError error={error} />
            {!waiting && (
                <HostActionButton needs="tunnels:open" size="sm" className="w-fit" loading={busy} onClick={() => void get()}>
                    {t(issued ? "tunnels:open.again" : "tunnels:open.get")}
                </HostActionButton>
            )}
        </>
    );
}

function useSecondsLeft(issued: NewTunnel | null): number {
    const [state, setState] = useState<{ of: NewTunnel | null; left: number }>({ of: null, left: 0 });
    if (state.of !== issued) setState({ of: issued, left: issued ? CODE_SECONDS : 0 });
    useEffect(() => {
        if (!issued) return;
        const end = Date.now() + CODE_SECONDS * 1000;
        const timer = window.setInterval(() => {
            const left = Math.max(0, Math.ceil((end - Date.now()) / 1000));
            setState({ of: issued, left });
            if (left === 0) window.clearInterval(timer);
        }, 1000);
        return () => window.clearInterval(timer);
    }, [issued]);
    return state.left;
}

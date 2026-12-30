import { type ReactNode, useState } from "react";
import { toast } from "sonner";

import ConfirmDialog from "@/components/ConfirmDialog";
import CopyBlock from "@/components/CopyBlock";
import Field from "@/components/Field";
import FormDialog from "@/components/FormDialog";
import { Alert } from "@/components/ui/alert";
import { Input } from "@/components/ui/input";
import { type StillHere, TOLD } from "@/components/useAction";
import {
    type AgentSupervisor,
    type Host,
    type RemovedHost,
    type StoppedAgent,
    archiveHost,
    removeHost,
    stopAgent,
} from "@/lib/api";
import { ApiError } from "@/lib/apiError";
import { hostName } from "@/lib/hostName";
import { useT } from "@/i18n";

import { OthersAtWork } from "./work/later";
import StartCommand from "./StartCommand";
import { useRejoin } from "./useRejoin";
import { cleanupCommand, supervisorCommand } from "./agentEndCommands";

interface Props {
    host: Host;
    /** The agent is connected. */
    live: boolean;
    open: boolean;
    onOpenChange: (open: boolean) => void;
}

export type HostEnd = "archive" | "stop" | "remove";

interface EndsProps extends Omit<Props, "open"> {
    asking?: HostEnd;
    onStopped: () => void;
    /** The host is not in the project any more. */
    onLeft: (leavePage?: boolean) => void;
}

// The questions that end a host or its agent. It stays while none is asked, as the
// answer of the last one may be on the screen.
export default function AgentEnd({ host, live, asking, onOpenChange, onStopped, onLeft }: EndsProps) {
    const asks = (what: HostEnd) => ({ host, open: asking === what, onOpenChange });
    return (
        <>
            <ArchiveHostDialog {...asks("archive")} onDone={onLeft} />
            <StopAgentDialog {...asks("stop")} onDone={onStopped} />
            <RemoveHostDialog {...asks("remove")} live={live} onDone={onLeft} />
        </>
    );
}

function ArchiveHostDialog({ host, open, onOpenChange, onDone }: Omit<Props, "live"> & { onDone: (leavePage: boolean) => void }) {
    const t = useT();
    const rejoin = useRejoin(host, open);

    async function archive(here: StillHere) {
        await rejoin.revoke();
        await archiveHost(host.project_id, host.id, "");
        toast.success(t("host:archive.done"));
        onDone(here());
    }

    return (
        <ConfirmDialog
            open={open}
            onOpenChange={onOpenChange}
            title={t("host:archive.title", { host: hostName(host) })}
            description={t("host:archive.what")}
            confirmLabel={t("common:actions.archive")}
            onConfirm={archive}
        >
            <OthersAtWork projectID={host.project_id} hostIDs={[host.id]} />
            {rejoin.hint}
        </ConfirmDialog>
    );
}

// What the server says in English only.
function useTold() {
    const t = useT();
    return (e: unknown) => {
        const code = e instanceof ApiError ? e.code : undefined;
        if (code === "already_running") return new Error(t("host:end.busy"));
        if (code === "needs_agent_upgrade") return new Error(t("host:stop.tooOld"));
        if (code === "timeout") return new Error(t("host:stop.noAnswer"));
        return e;
    };
}

// StopAgentDialog asks, stops the agent, and shows how to start it again, or
// what would have started it.
export function StopAgentDialog({ host, open, onOpenChange, onDone }: Omit<Props, "live"> & { onDone: () => void }) {
    const t = useT();
    const told = useTold();
    const [stopped, setStopped] = useState<StoppedAgent>();
    const [supervisor, setSupervisor] = useState<AgentSupervisor>();
    const name = hostName(host);

    async function stop() {
        try {
            setStopped(await stopAgent(host.project_id, host.id));
            onDone();
        } catch (e) {
            const by = e instanceof ApiError ? e.body.supervisor : undefined;
            if (!by?.kind) throw told(e);
            setSupervisor(by);
        }
    }

    return (
        <>
            <ConfirmDialog
                open={open}
                onOpenChange={onOpenChange}
                title={t("host:stop.title", { host: name })}
                description={t("host:stop.what")}
                confirmLabel={t("host:stop.confirm")}
                destructive
                onConfirm={stop}
                stays
            >
                <OthersAtWork projectID={host.project_id} hostIDs={[host.id]} />
            </ConfirmDialog>
            {stopped && (
                <Outcome title={t("host:stop.done", { host: name })} onClose={() => setStopped(undefined)}>
                    <StartCommand stopped={stopped} windows={host.os === "windows"} />
                </Outcome>
            )}
            {supervisor && (
                <Outcome title={t("host:stop.not", { host: name })} onClose={() => setSupervisor(undefined)}>
                    <Alert tone="warning">{t(`host:end.stopBy.${supervisor.kind}`, { name: supervisor.name || "?" })}</Alert>
                    <SupervisorCommand supervisor={supervisor} />
                </Outcome>
            )}
        </>
    );
}

// RemoveHostDialog wants the name typed, removes the host, and shows what is
// left on it.
export function RemoveHostDialog({ host, live, open, onOpenChange, onDone }: Props & { onDone: (leavePage: boolean) => void }) {
    const t = useT();
    const told = useTold();
    const [typed, setTyped] = useState("");
    const [removed, setRemoved] = useState<RemovedHost>();
    const rejoin = useRejoin(host, open);
    const name = hostName(host);

    async function remove(here: StillHere) {
        await rejoin.revoke();
        const answer = await removeHost(host.project_id, host.id).catch((e) => {
            throw told(e);
        });
        if (here()) return setRemoved(answer);
        onDone(false);
        // What is left to do on the host is said only once: the message stays until it is closed.
        if (answer.agent !== "removed" || answer.left.length > 0 || answer.supervisor) {
            toast.warning(t("host:remove.done", { host: name }), {
                description: <div className="grid min-w-0 gap-2"><Removed removed={answer} host={host} /></div>,
                duration: Infinity,
                closeButton: true,
            });
            return TOLD;
        }
    }

    return (
        <>
            <ConfirmDialog
                open={open}
                onOpenChange={(next) => {
                    setTyped("");
                    onOpenChange(next);
                }}
                title={t("host:remove.title", { host: name })}
                description={t(live ? (host.look_only ? "host:remove.whatLookOnly" : "host:remove.what") : "host:remove.whatOffline")}
                confirmLabel={t("host:remove.confirm")}
                confirmDisabled={typed.trim() !== name}
                destructive
                onConfirm={remove}
            >
                <OthersAtWork projectID={host.project_id} hostIDs={[host.id]} />
                {rejoin.hint}
                <Field label={t("host:remove.type", { host: name })}>
                    <Input value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" spellCheck={false} />
                </Field>
            </ConfirmDialog>
            {removed && (
                <Outcome title={t("host:remove.done", { host: name })} onClose={() => onDone(true)}>
                    <Removed removed={removed} host={host} />
                </Outcome>
            )}
        </>
    );
}

function Removed({ removed, host }: { removed: RemovedHost; host: Host }) {
    const t = useT();
    const { left, left_more: more = 0, supervisor } = removed;
    if (removed.agent !== "removed") {
        return (
            <>
                <Alert tone="warning">{t(`host:remove.${host.look_only && removed.agent === "no_answer" ? "lookOnly" : removed.agent}`)}</Alert>
                <p>{t(host.os === "windows" ? "host:remove.cleanupWindows" : "host:remove.cleanup")}</p>
                <CopyBlock text={cleanupCommand(host.os)} />
            </>
        );
    }
    return (
        <>
            <p>{t(left.length ? "host:remove.partly" : "host:remove.clean")}</p>
            {left.length > 0 && (
                <ul className="grid max-h-60 gap-2 overflow-y-auto" data-testid="agent-left">
                    {left.map((l) => (
                        <li key={l.path}>
                            <span className="font-mono text-xs break-all">{l.path}</span>
                            <br />
                            <span className="text-text-secondary">
                                {t(`host:remove.left.${l.reason}`)}
                                {l.message && ` (${l.message})`}
                            </span>
                        </li>
                    ))}
                    {more > 0 && <li>{t("host:remove.leftMore", { count: more })}</li>}
                </ul>
            )}
            {supervisor && (
                <>
                    <Alert tone="warning">{t(`host:end.removeBy.${supervisor.kind}`, { name: supervisor.name || "?" })}</Alert>
                    <SupervisorCommand supervisor={supervisor} />
                </>
            )}
        </>
    );
}

function SupervisorCommand({ supervisor }: { supervisor: AgentSupervisor }) {
    const command = supervisorCommand(supervisor);
    return command && <CopyBlock text={command} />;
}

function Outcome({ title, onClose, children }: { title: string; onClose: () => void; children: ReactNode }) {
    return (
        <FormDialog open onOpenChange={(open) => !open && onClose()} title={title}>
            {children}
        </FormDialog>
    );
}

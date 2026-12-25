import { type KeyboardEvent, useEffect, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { CircleDot, CircleOff } from "lucide-react";
import { Link } from "react-router-dom";
import { toast } from "sonner";

import OptionSelect from "@/components/OptionSelect";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import DesktopBar from "@/desktop/DesktopBar";
import CertificateQuestion from "@/desktop/CertificateQuestion";
import SignIn from "@/desktop/SignIn";
import { useDesktop } from "@/desktop/useDesktop";
import { useTyping } from "@/desktop/useTyping";
import type { Quality } from "@/desktop/viewer";
import { useT } from "@/i18n";
import { useCurrentProject } from "@/layout/ProjectShell";
import { projectHref } from "@/layout/nav";
import { type DesktopPolicy, getDesktopPolicy } from "@/lib/api";
import { readText } from "@/lib/clipboard";
import { qk } from "@/lib/queryKeys";
import { focusOr } from "@/lib/returnFocus";

import { HostActionButton, useHostContext } from "./HostContext";
import type { PluginUIProps } from "./plugins/registry";

// DesktopTab shows a desktop of the host in the page (#645).
export default function DesktopTab({ projectID, agentID, active }: PluginUIProps) {
    const t = useT();
    const { host } = useHostContext();
    const policy = useQuery({
        queryKey: qk.desktopPolicy(projectID),
        queryFn: () => getDesktopPolicy(projectID),
        enabled: active,
    });
    if (!policy.data) return <StateView state="loading" error={policy.error} onRetry={policy.refetch} />;
    const { server_enabled, enabled, ports } = policy.data;
    const works = host.forwards_ports && server_enabled && enabled && ports.length > 0;
    return (
        <Section title={t("desktop:open.title")}>
            {works ? <Screen projectID={projectID} agentID={agentID} policy={policy.data} /> : <Off policy={policy.data} />}
        </Section>
    );
}

// Off says what keeps a desktop from being shown, and who can change it.
function Off({ policy }: { policy: DesktopPolicy }) {
    const t = useT();
    const project = useCurrentProject();
    const { host } = useHostContext();
    if (!host.forwards_ports) return <Alert tone="warning">{t("desktop:open.agent")}</Alert>;
    if (!policy.server_enabled) return <Alert tone="warning">{t("desktop:policy.serverOff")}</Alert>;
    return (
        <Alert
            tone="warning"
            action={
                <Button asChild size="sm" variant="outline">
                    <Link to={projectHref(project.slug, "settings/remote-desktop")}>{t("desktop:open.settings")}</Link>
                </Button>
            }
        >
            {t(policy.enabled ? "desktop:open.noPorts" : "desktop:open.projectOff")}
        </Alert>
    );
}

function portLabel(t: ReturnType<typeof useT>, value: string): string {
    const [protocol, port = ""] = value.split(":");
    return t(protocol === "rdp" ? "desktop:open.portRdp" : "desktop:open.port", { port });
}

/** What somebody must know before they connect. */
function Notice({ vnc, recorded }: { vnc: boolean; recorded: boolean }) {
    const t = useT();
    return (
        <>
            <p className="max-w-180 text-sm text-text-secondary">{t(vnc ? "desktop:open.what" : "desktop:open.whatRdp")}</p>
            <Alert tone="warning" icon={recorded ? <CircleDot className="text-danger" /> : <CircleOff className="text-warning" />}>
                {t(recorded ? "desktop:open.recorded" : "desktop:open.notRecorded")}
            </Alert>
        </>
    );
}

interface ScreenProps {
    projectID: string;
    agentID: string;
    policy: DesktopPolicy;
}

function Screen({ projectID, agentID, policy }: ScreenProps) {
    const t = useT();
    const { host } = useHostContext();
    const whole = useRef<HTMLDivElement>(null);
    const picture = useRef<HTMLDivElement>(null);
    const [quality, setQuality] = useState<Quality>("balanced");
    const [chosen, setChosen] = useState("");
    const { state, silent, viewer, start, stop } = useDesktop(picture, quality);
    const typing = useTyping(viewer);
    const busy = typing.progress !== undefined;
    useEffect(() => {
        if (!busy) viewer.current?.focus();
    }, [busy, viewer]);
    // What was used of an ended desktop is gone.
    const choice = useRef<HTMLDivElement>(null);
    const before = useRef(state.at);
    useEffect(() => {
        const ended = before.current !== "idle" && state.at === "idle";
        before.current = state.at;
        const now = document.activeElement;
        if (ended && (now === document.body || whole.current?.contains(now))) {
            focusOr(choice.current?.querySelector<HTMLElement>("[data-slot=button]"));
        }
    }, [state.at]);
    // As it was told, also if the switch changes while the desktop is open.
    const [recorded, setRecorded] = useState(policy.recorded);
    const which = policy.ports.includes(chosen) ? chosen : policy.ports[0]!;
    const [protocol = "", port = ""] = which.split(":");
    const vnc = protocol === "vnc";
    const pastes = policy.clipboard && vnc;

    function connect() {
        setRecorded(policy.recorded);
        void start({ projectID, agentID, protocol, port, recorded: policy.recorded });
    }
    function changeQuality(next: Quality) {
        setQuality(next);
        viewer.current?.setQuality?.(next);
    }
    async function paste() {
        try {
            const text = await readText();
            viewer.current?.paste?.(text);
            viewer.current?.focus();
        } catch {
            toast.error(t("desktop:bar.pasteFailed"));
        }
    }
    // The clipboard is read when somebody pastes, and at no other time.
    function pasteKey(e: KeyboardEvent) {
        if (!pastes || e.code !== "KeyV" || !(e.ctrlKey || e.metaKey) || e.altKey || e.shiftKey) return;
        e.preventDefault();
        e.stopPropagation();
        void paste();
    }

    return (
        <div className="grid gap-3">
            {state.at === "idle" && (
                <>
                    <Notice vnc={vnc} recorded={policy.recorded} />
                    {state.message && <Alert tone="warning">{state.message}</Alert>}
                    <div ref={choice} className="flex flex-wrap items-center gap-2">
                        {policy.ports.length > 1 && (
                            <OptionSelect
                                size="sm"
                                className="w-auto"
                                aria-label={t("desktop:open.which")}
                                value={which}
                                onChange={setChosen}
                                options={policy.ports.map((value) => ({ value, label: portLabel(t, value) }))}
                            />
                        )}
                        <HostActionButton needs="desktops:open" size="sm" onClick={connect}>
                            {t("desktop:open.connect")}
                        </HostActionButton>
                    </div>
                </>
            )}
            {state.at === "connecting" && <StateView state="loading" text={t("desktop:open.connecting")} />}
            {state.at === "signIn" && (
                <SignIn
                    needs={state.needs}
                    rdp={!vnc}
                    onSubmit={(credentials) => state.answer(credentials)}
                    onCancel={stop}
                />
            )}
            {state.at === "certificate" && <CertificateQuestion certificate={state.certificate} onAccept={state.accept} onCancel={stop} />}
            <div ref={whole} className={state.at === "open" ? "grid grid-rows-[auto_1fr] gap-2 bg-background" : "hidden"}>
                <DesktopBar
                    recorded={recorded}
                    quality={quality}
                    onQuality={vnc ? changeQuality : undefined}
                    onType={(text) => {
                        typing.type(text);
                        viewer.current?.focus();
                    }}
                    typing={typing.progress}
                    onCancelTyping={typing.cancel}
                    typesByLayout={vnc}
                    onCtrlAltDel={() => {
                        viewer.current?.ctrlAltDel();
                        viewer.current?.focus();
                    }}
                    onPaste={pastes ? () => void paste() : undefined}
                    onFullScreen={() => void whole.current?.requestFullscreen()}
                    onDisconnect={stop}
                />
                <div className="relative h-[70vh] min-h-80 in-[:fullscreen]:h-full">
                    <div
                        ref={picture}
                        role="application"
                        aria-label={t("desktop:bar.screen", { host: host.hostname ?? "" })}
                        className="size-full overflow-hidden rounded-lg bg-surface"
                        inert={busy}
                        onKeyDownCapture={pasteKey}
                    />
                    {silent && (
                        <div className="pointer-events-none absolute inset-x-4 top-4">
                            <Alert tone="warning" className="bg-background">
                                {t("desktop:bar.silent")}
                            </Alert>
                        </div>
                    )}
                </div>
            </div>
        </div>
    );
}

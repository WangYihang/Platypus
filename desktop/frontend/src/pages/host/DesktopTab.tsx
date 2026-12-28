import { type ComponentProps, type RefObject, useCallback, useEffect, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { CircleDot, CircleOff } from "lucide-react";
import { Link } from "react-router-dom";

import OptionSelect from "@/components/OptionSelect";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import DesktopBar from "@/desktop/DesktopBar";
import CertificateQuestion from "@/desktop/CertificateQuestion";
import { pasteInto } from "@/desktop/clipboard";
import { pasteKey } from "@/desktop/DesktopKeys";
import LivePointer from "@/desktop/LivePointer";
import SignIn from "@/desktop/SignIn";
import SilentNotice from "@/desktop/SilentNotice";
import { type State, useDesktop } from "@/desktop/useDesktop";
import { useTyping } from "@/desktop/useTyping";
import type { Quality } from "@/desktop/viewer";
import DropZone from "@/drop/DropZone";
import { pickFor } from "@/drop/pickers";
import { findPlace } from "@/drop/place";
import { useT } from "@/i18n";
import { useCurrentProject } from "@/layout/ProjectShell";
import { projectHref, sharedHref } from "@/layout/nav";
import { type DesktopPolicy, getDesktopPolicy } from "@/lib/api";
import { pageAddress } from "@/lib/clientSetup";
import { qk } from "@/lib/queryKeys";
import { focusOr } from "@/lib/returnFocus";
import { useTerminals } from "@/terminal/terminals";
import ActStrips, { EndedByAct, useActsOn } from "@/share/ActStrips";
import ShareBar from "@/share/ShareBar";
import ShareButton from "@/share/ShareButton";
import type { OwnShare } from "@/share/owner";

import { HostActionButton, useHostContext } from "./HostContext";
import OthersAtWork from "./work/OthersAtWork";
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

/** What is on the page until the desktop is. */
function Opening({ state, rdp, account, onCancel, onAccount }: { state: State; rdp: boolean; account: string; onCancel: () => void; onAccount: (name: string) => void }) {
    const t = useT();
    switch (state.at) {
        case "connecting":
            return <StateView state="loading" text={t("desktop:open.connecting")} />;
        case "signIn":
            return (
                <SignIn
                    needs={state.needs}
                    rdp={rdp}
                    again={state.again}
                    name={state.again ? account : ""}
                    onSubmit={(credentials) => {
                        onAccount(credentials.username);
                        state.answer(credentials);
                    }}
                    onCancel={onCancel}
                />
            );
        case "certificate":
            return <CertificateQuestion certificate={state.certificate} onAccept={state.accept} onCancel={onCancel} />;
        default:
            return null;
    }
}

function GuestPointer({ screen, share }: { screen: RefObject<HTMLElement | null>; share?: OwnShare }) {
    const guest = share?.guests.find((g) => g.id === share.typing);
    return guest && share?.pointer && <LivePointer screen={screen} pointer={share.pointer} name={guest.name} />;
}

// The desktop that was chosen on each host, until the page is loaded again.
const chosenBefore = new Map<string, string>();

function useChosenPort(agentID: string, ports: readonly string[]) {
    const [chosen, setChosen] = useState(chosenBefore.get(agentID) ?? "");
    const choose = (next: string) => {
        chosenBefore.set(agentID, next);
        setChosen(next);
    };
    return [ports.includes(chosen) ? chosen : ports[0]!, choose] as const;
}

function PortChoice({ ports, which, choose }: { ports: readonly string[]; which: string; choose: (next: string) => void }) {
    const t = useT();
    if (ports.length < 2) return null;
    return (
        <OptionSelect
            size="sm"
            className="w-auto"
            aria-label={t("desktop:open.which")}
            value={which}
            onChange={choose}
            options={ports.map((value) => ({ value, label: portLabel(t, value) }))}
        />
    );
}

function WhyEnded({ state, ...by }: { state: State } & ComponentProps<typeof EndedByAct>) {
    if (state.at !== "idle" || !state.message) return null;
    return (
        <Alert tone="warning">
            {state.message}
            {state.hostWentAway && <EndedByAct {...by} />}
        </Alert>
    );
}

/** The picture has its place, also while the page connects again. */
const shows = ({ at }: State) => at === "open" || at === "away";

/** The questions are not in what fills the screen. */
function useQuestionsInSight({ at }: State) {
    const asks = at === "signIn" || at === "certificate";
    useEffect(() => {
        if (asks && document.fullscreenElement) void document.exitFullscreen();
    }, [asks]);
}

function LineNotice({ state, silent }: { state: State; silent: boolean }) {
    const t = useT();
    if (state.at === "away") return <SilentNotice text={t("desktop:bar.away")} />;
    return silent && <SilentNotice text={t("desktop:bar.silent")} />;
}

function Screen({ projectID, agentID, policy }: ScreenProps) {
    const t = useT();
    const { host } = useHostContext();
    const { slug } = useCurrentProject();
    const whole = useRef<HTMLDivElement>(null);
    const picture = useRef<HTMLDivElement>(null);
    const [quality, setQuality] = useState<Quality>("balanced");
    const [which, choose] = useChosenPort(agentID, policy.ports);
    const { state, silent, viewer, start, stop, share, id } = useDesktop(picture, quality);
    const typing = useTyping(viewer);
    const [acts, forgetActs] = useActsOn(host.id, state.at === "open");
    const strips = useTerminals((s) => (s.open ? s.shells.find((shell) => shell.id === s.activeID && shell.host.id === host.id)?.acts : undefined));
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
    useQuestionsInSight(state);
    // As it was told, also if the switch changes while the desktop is open.
    const [recorded, setRecorded] = useState(policy.recorded);
    const [protocol = "", port = ""] = which.split(":");
    const vnc = protocol === "vnc";
    const pastes = policy.clipboard && vnc;

    function connect() {
        setRecorded(policy.recorded);
        forgetActs();
        void start({ projectID, agentID, protocol, port, recorded: policy.recorded });
    }
    function changeQuality(next: Quality) {
        setQuality(next);
        viewer.current?.setQuality?.(next);
    }
    const paste = pastes ? () => void pasteInto(viewer.current) : undefined;
    const back = useCallback(() => viewer.current?.focus(), [viewer]);
    // Who sits there is only asked of the host; this is a proposal.
    const [account, setAccount] = useState("");
    const findDropPlace = useCallback(() => findPlace(projectID, id ?? ""), [projectID, id]);

    return (
        <div className="grid gap-3">
            {state.at === "idle" && (
                <>
                    <Notice vnc={vnc} recorded={policy.recorded} />
                    <WhyEnded state={state} acts={acts} strips={strips} />
                    <OthersAtWork projectID={projectID} hostIDs={[host.id]} kind="desktop">
                        {!vnc && <p>{t("desktop:open.sameAccount")}</p>}
                    </OthersAtWork>
                    <div ref={choice} className="flex flex-wrap items-center gap-2">
                        <PortChoice ports={policy.ports} which={which} choose={choose} />
                        <HostActionButton needs="desktops:open" size="sm" onClick={connect}>
                            {t("desktop:open.connect")}
                        </HostActionButton>
                    </div>
                </>
            )}
            <Opening state={state} rdp={!vnc} account={account} onCancel={stop} onAccount={setAccount} />
            <div ref={whole} className={shows(state) ? "flex flex-col gap-2 bg-background" : "hidden"}>
                <DesktopBar
                    recorded={recorded}
                    quality={quality}
                    onQuality={vnc ? changeQuality : undefined}
                    onType={typing.type}
                    typing={typing.progress}
                    onCancelTyping={typing.cancel}
                    typesByLayout={vnc}
                    onCtrlAltDel={() => {
                        viewer.current?.ctrlAltDel();
                        back();
                    }}
                    onPaste={paste}
                    share={share && <ShareButton what="desktop" className="h-8" share={share} link={pageAddress() + sharedHref(slug, share.id)} onDone={back} />}
                    onUpload={() => pickFor(`desktop ${host.id}`)}
                    onFullScreen={() => void whole.current?.requestFullscreen()}
                    onDisconnect={stop}
                />
                {share && <ShareBar what="desktop" share={share} onDone={back} />}
                <ActStrips acts={acts} onClose={() => { forgetActs(); back(); }} />
                <div className="relative h-[70vh] min-h-80 w-full overflow-hidden rounded-lg bg-surface in-[:fullscreen]:h-auto in-[:fullscreen]:flex-1">
                    <DropZone desktop id={`desktop ${host.id}`} projectId={projectID} host={host.hostname ?? ""} find={findDropPlace} account={account} onLeave={back}>
                        <div
                            ref={picture}
                            role="application"
                            aria-label={t("desktop:bar.screen", { host: host.hostname ?? "" })}
                            className="size-full"
                            inert={typing.busy}
                            onKeyDownCapture={paste && pasteKey(paste)}
                        />
                        <GuestPointer screen={picture} share={share} />
                    </DropZone>
                    <LineNotice state={state} silent={silent} />
                </div>
            </div>
        </div>
    );
}

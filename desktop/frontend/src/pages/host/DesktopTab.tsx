import { useEffect, useRef, useState } from "react";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { getSession } from "@/lib/auth";

import type { PluginUIProps } from "./plugins/registry";

// PROTOTYPE of docs/design/remote-desktop.md (#645), not to be merged: its
// texts are not translated, and its errors are those of the clients.

interface Login {
    protocol: "vnc" | "rdp";
    port: string;
    username: string;
    password: string;
    // RDP: whether the desktop asks for the password before the session (NLA).
    nla: boolean;
}

interface Running {
    stop: () => void;
    ctrlAltDel: () => void;
    // Types text that no key has, such as what an input method made.
    type: (text: string) => void;
}

type Open = (at: HTMLElement, url: string, protocols: string[], login: Login, ended: (why: string) => void) => Promise<Running>;

const openVNC: Open = async (at, url, protocols, login, ended) => {
    const { default: RFB } = await import("@novnc/novnc");
    const rfb = new RFB(at, url, {
        wsProtocols: protocols,
        credentials: { username: login.username, password: login.password, target: "" },
    });
    rfb.resizeSession = true;
    rfb.scaleViewport = true;
    // For the measurements: ?quality=3&compression=6 of the page.
    const wish = new URLSearchParams(window.location.search);
    rfb.qualityLevel = Number(wish.get("quality") ?? 6);
    rfb.compressionLevel = Number(wish.get("compression") ?? 2);
    rfb.addEventListener("securityfailure", (e: CustomEvent<{ reason?: string }>) => ended(e.detail.reason ?? "not signed in"));
    rfb.addEventListener("disconnect", (e: CustomEvent<{ clean: boolean }>) => ended(e.detail.clean ? "closed" : "the connection broke"));
    rfb.addEventListener("clipboard", (e: CustomEvent<{ text: string }>) => void navigator.clipboard?.writeText(e.detail.text).catch(() => {}));
    await new Promise<void>((resolve, reject) => {
        rfb.addEventListener("connect", () => resolve());
        rfb.addEventListener("disconnect", () => reject(new Error("no connection, or not signed in")));
    });
    rfb.focus();
    // The clipboard of this machine, whenever the user turns to the desktop.
    at.addEventListener("focusin", () => void navigator.clipboard?.readText().then((text) => text && rfb.clipboardPasteFrom(text)).catch(() => {}));
    return {
        stop: () => rfb.disconnect(),
        ctrlAltDel: () => rfb.sendCtrlAltDel(),
        type: (text) => {
            for (const char of text) {
                const code = char.codePointAt(0)!;
                // The keysym of a character.
                rfb.sendKey(code < 0x100 ? code : 0x01000000 + code, "");
            }
        },
    };
};

const openRDP: Open = async (at, url, protocols, login, ended) => {
    const [rdp] = await Promise.all([import("@devolutions/iron-remote-desktop-rdp"), import("@devolutions/iron-remote-desktop")]);
    await rdp.init("WARN");
    const el = document.createElement("iron-remote-desktop") as HTMLElement & { module: unknown };
    el.setAttribute("scale", "real");
    el.module = rdp.Backend;
    const ready = new Promise<import("@devolutions/iron-remote-desktop").UserInteraction>((resolve) =>
        el.addEventListener("ready", (e) => resolve((e as CustomEvent<{ irgUserInteraction: import("@devolutions/iron-remote-desktop").UserInteraction }>).detail.irgUserInteraction), { once: true }),
    );
    at.append(el);
    const ui = await ready;
    const size = { width: Math.floor(at.clientWidth / 4) * 4, height: Math.floor(at.clientHeight / 4) * 4 };
    const config = ui
        .configBuilder()
        // The server ignores where the client wants to go.
        .withDestination("127.0.0.1:3389")
        .withProxyAddress(url)
        .withAuthToken("none")
        .withWebSocketProtocols(protocols)
        .withDesktopSize(size)
        .withExtension(rdp.credentialsCallback(() => ({ username: login.username, password: login.password })))
        .withExtension(rdp.enableCredssp(login.nla))
        .withExtension(rdp.displayControl(true))
        .build();
    const session = await ui.connect(config);
    ui.setVisibility(true);
    session.run().then(
        (end) => ended(end.reason()),
        (e: unknown) => ended(describe(e)),
    );
    let timer = 0;
    const resized = new ResizeObserver(() => {
        window.clearTimeout(timer);
        timer = window.setTimeout(() => ui.resize(Math.floor(at.clientWidth / 4) * 4, Math.floor(at.clientHeight / 4) * 4), 300);
    });
    resized.observe(at);
    return {
        stop: () => {
            resized.disconnect();
            ui.shutdown();
        },
        ctrlAltDel: () => ui.ctrlAltDel(),
        type: (text) => {
            const canvas = el.shadowRoot?.querySelector("canvas");
            canvas?.focus();
            ui.setKeyboardUnicodeMode(true);
            for (const key of text) for (const type of ["keydown", "keyup"]) canvas?.dispatchEvent(new KeyboardEvent(type, { key, bubbles: true, composed: true, cancelable: true }));
            ui.setKeyboardUnicodeMode(false);
        },
    };
};

function describe(e: unknown): string {
    if (e && typeof e === "object" && "backtrace" in e) return (e as { backtrace: () => string }).backtrace();
    return String(e);
}

export default function DesktopTab({ projectID, agentID, hostOS }: PluginUIProps) {
    const screen = useRef<HTMLDivElement>(null);
    const running = useRef<Running | null>(null);
    const [login, setLogin] = useState<Login>({ protocol: hostOS === "windows" ? "rdp" : "vnc", port: "", username: "", password: "", nla: hostOS === "windows" });
    const [state, setState] = useState<"idle" | "connecting" | "open">("idle");
    const [message, setMessage] = useState("");
    useEffect(() => () => running.current?.stop(), []);

    const ended = (why: string) => {
        running.current = null;
        screen.current?.replaceChildren();
        setState("idle");
        setMessage(why);
    };
    const connect = async () => {
        const session = getSession();
        if (!session || !screen.current) return;
        setMessage("");
        setState("connecting");
        const query = new URLSearchParams({ protocol: login.protocol, ...(login.port && { port: login.port }) });
        const url = `${session.serverURL.replace(/^http/, "ws")}/api/v1/projects/${encodeURIComponent(projectID)}/agents/${encodeURIComponent(agentID)}/desktop/ws?${query}`;
        const open = login.protocol === "vnc" ? openVNC : openRDP;
        try {
            running.current = await open(screen.current, url, ["desktop", "Bearer." + session.sessionToken], login, ended);
            // The password is only needed for this.
            setLogin((l) => ({ ...l, password: "" }));
            setState("open");
        } catch (e) {
            ended(describe(e));
        }
    };
    const set = (change: Partial<Login>) => setLogin((l) => ({ ...l, ...change }));

    return (
        <div className="grid gap-3">
            {state === "idle" ? (
                <form
                    className="flex flex-wrap items-center gap-2"
                    onSubmit={(e) => {
                        e.preventDefault();
                        void connect();
                    }}
                >
                    <select aria-label="Protocol" value={login.protocol} onChange={(e) => set({ protocol: e.target.value as Login["protocol"] })}>
                        <option value="vnc">VNC</option>
                        <option value="rdp">RDP</option>
                    </select>
                    <Input className="w-24" placeholder={login.protocol === "vnc" ? "5900" : "3389"} aria-label="Port" value={login.port} onChange={(e) => set({ port: e.target.value })} />
                    <Input className="w-40" placeholder="User" aria-label="User" autoComplete="off" value={login.username} onChange={(e) => set({ username: e.target.value })} />
                    <Input className="w-40" placeholder="Password" aria-label="Password" type="password" autoComplete="off" value={login.password} onChange={(e) => set({ password: e.target.value })} />
                    {login.protocol === "rdp" && (
                        <label className="flex items-center gap-1">
                            <input type="checkbox" checked={login.nla} onChange={(e) => set({ nla: e.target.checked })} /> NLA
                        </label>
                    )}
                    <Button type="submit">Connect</Button>
                </form>
            ) : (
                <div className="flex gap-2">
                    <Button size="sm" variant="outline" onClick={() => running.current?.ctrlAltDel()}>Ctrl+Alt+Del</Button>
                    <Button size="sm" variant="outline" onClick={() => running.current?.stop()}>Disconnect</Button>
                    <Input
                        className="w-72"
                        aria-label="Type text"
                        placeholder="Type with an input method, Enter sends"
                        onKeyDown={(e) => {
                            e.stopPropagation();
                            if (e.key !== "Enter" || e.nativeEvent.isComposing) return;
                            running.current?.type(e.currentTarget.value);
                            e.currentTarget.value = "";
                        }}
                    />
                    <span role="status">{state}</span>
                </div>
            )}
            {message && <p role="alert">{message}</p>}
            <div ref={screen} data-testid="desktop" className="h-[70vh] w-full overflow-hidden bg-black" />
        </div>
    );
}

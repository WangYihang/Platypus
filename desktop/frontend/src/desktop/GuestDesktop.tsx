import { useEffect, useRef, useState } from "react";
import { decompress } from "fzstd";

import { useT } from "@/i18n";
import type { AboutDesktop, Screen } from "@/share/useGuest";

import DesktopKeys, { pasteInto, pasteKey } from "./DesktopKeys";
import LivePointer from "./LivePointer";
import { Picture, updateOf } from "./picture";
import { Controls, rdpKeys } from "./rdpControls";
import type { Viewer } from "./viewer";
import { vncKeys } from "./vnc";

interface Props {
    setScreen: (screen: Screen | null) => void;
    about: AboutDesktop;
    /** Of the owner, or of another guest. */
    pointer?: { x: number; y: number; name: string };
    mayType: boolean;
    onInput: (message: Uint8Array<ArrayBuffer>) => void;
    onError: (error: unknown) => void;
}

/** The desktop of somebody else, with their keyboard and mouse while mayType. */
export default function GuestDesktop({ setScreen, about, pointer, mayType, onInput, onError }: Props) {
    const t = useT();
    const at = useRef<HTMLDivElement>(null);
    const [viewer, setViewer] = useState<Guest>();
    const { width, height, protocol } = about;
    const tell = useRef({ onInput, onError });
    useEffect(() => {
        tell.current = { onInput, onError };
    }, [onInput, onError]);

    useEffect(() => {
        const element = at.current!;
        let gone = false;
        let picture: Picture | undefined;
        const early: Uint8Array[] = [];
        const show = (data: Uint8Array) => {
            try {
                for (const message of updateOf(decompress(data))) picture!.show(message);
            } catch (e) {
                tell.current.onError(e);
            }
        };
        setScreen({ clear: () => {}, size: () => {}, output: (data) => (picture ? show(data) : early.push(data)) });
        Picture.open(element, width, height).then((opened) => {
            if (gone) return opened.close();
            picture = opened;
            early.splice(0).forEach(show);
            setViewer(new Guest(opened, element, protocol === "rdp", (message) => tell.current.onInput(message)));
        }, (e: unknown) => tell.current.onError(e));
        return () => {
            gone = true;
            setScreen(null);
            picture?.close();
            element.replaceChildren();
        };
    }, [setScreen, width, height, protocol]);

    useEffect(() => viewer?.control(mayType), [viewer, mayType]);

    const paste = mayType && about.clipboard ? () => void pasteInto(viewer) : undefined;
    return (
        <div className="flex size-full flex-col gap-2">
            {mayType && viewer && (
                <div className="flex flex-wrap items-center gap-2">
                    <DesktopKeys onType={viewer.type} typesByLayout={protocol === "vnc"} onCtrlAltDel={viewer.ctrlAltDel} onPaste={paste} />
                </div>
            )}
            <div className="relative min-h-0 flex-1 overflow-hidden rounded-lg bg-surface">
                {/* The picture has no pointer in it. */}
                <div
                    ref={at}
                    role="application"
                    aria-label={t("desktop:bar.screen", { host: about.host })}
                    className="size-full [&_canvas]:cursor-default!"
                    onKeyDownCapture={paste && pasteKey(paste)}
                />
                {pointer && <LivePointer screen={at} pointer={pointer} name={pointer.name} />}
            </div>
        </div>
    );
}

/** What a guest does goes in the protocol that the desktop speaks, whatever shows the picture. */
class Guest implements Viewer {
    private readonly controls?: Controls;
    readonly type: Viewer["type"];
    readonly ctrlAltDel: Viewer["ctrlAltDel"];
    readonly paste: Viewer["paste"];

    constructor(
        private readonly picture: Picture,
        element: HTMLElement,
        rdp: boolean,
        private readonly send: (message: Uint8Array<ArrayBuffer>) => void,
    ) {
        if (rdp) this.controls = new Controls(element.querySelector("canvas")!);
        ({ type: this.type, ctrlAltDel: this.ctrlAltDel, paste: this.paste } = this.controls ? rdpKeys(this.controls) : vncKeys(picture.rfb));
    }

    control(may: boolean) {
        const to = may ? this.send : undefined;
        if (this.controls) this.controls.to = to;
        else this.picture.control(to);
        if (may) this.focus();
    }

    focus() {
        this.picture.rfb.focus();
    }

    close() {
        this.picture.close();
    }
}

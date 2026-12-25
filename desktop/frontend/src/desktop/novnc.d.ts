// What is used of noVNC, which has no types.
declare module "@novnc/novnc" {
    interface Events {
        connect: undefined;
        credentialsrequired: { types: string[] };
        securityfailure: { status: number; reason?: string };
        clipboard: { text: string };
    }
    export default class RFB {
        constructor(target: HTMLElement, channel: WebSocket);
        resizeSession: boolean;
        scaleViewport: boolean;
        viewOnly: boolean;
        // Not public: what is still to be read, and to be painted.
        _sock: { _rQi: number; _rQlen: number };
        _display: { pending(): boolean };
        // Not public either: null where the desktop does not tell, and until it does.
        _remoteCapsLock: boolean | null;
        // Not public: what the desktop knows of the extended clipboard.
        _clipboardServerCapabilitiesFormats: Record<number, boolean>;
        _clipboardServerCapabilitiesActions: Record<number, boolean>;
        qualityLevel: number;
        compressionLevel: number;
        focus(): void;
        disconnect(): void;
        sendCredentials(credentials: { username?: string; password?: string }): void;
        sendCtrlAltDel(): void;
        sendKey(keysym: number, code: string | null, down?: boolean): void;
        clipboardPasteFrom(text: string): void;
        addEventListener<K extends keyof Events>(type: K, listener: (e: CustomEvent<Events[K]>) => void): void;
    }
}

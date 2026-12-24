// PROTOTYPE (#645): what DesktopTab uses of noVNC, which has no types.
declare module "@novnc/novnc" {
    export default class RFB {
        constructor(target: HTMLElement, url: string | WebSocket, options?: { wsProtocols?: string[]; credentials?: Record<string, string> });
        resizeSession: boolean;
        scaleViewport: boolean;
        qualityLevel: number;
        compressionLevel: number;
        focus(): void;
        disconnect(): void;
        sendCtrlAltDel(): void;
        sendKey(keysym: number, code: string, down?: boolean): void;
        clipboardPasteFrom(text: string): void;
        addEventListener<T>(type: string, listener: (e: CustomEvent<T>) => void): void;
    }
}

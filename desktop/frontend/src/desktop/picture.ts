import type RFBType from "@novnc/novnc";

const PIXELS = [32, 24, 0, 1, 0, 255, 0, 255, 0, 255, 0, 8, 16];
// One black point that opens the stream of ZRLE, which the messages of a
// recording go on with. The first picture paints it over.
const OPENS_ZRLE = [0, 0, 0, 1, 0, 0, 0, 0, 0, 1, 0, 1, 0, 0, 0, 16, 0, 0, 0, 11, 0x78, 1, 0, 4, 0, 251, 255, 1, 0, 0, 0];

/** Messages with input: a key, the pointer and a key with its place. */
const INPUT = new Set([4, 5, 255]);

interface Wire {
    onmessage: ((e: { data: ArrayBuffer }) => void) | null;
    send: (message: Uint8Array) => void;
}

/** Shows messages of RFB with noVNC, on a connection that is only an object. */
export class Picture {
    private constructor(
        readonly rfb: RFBType,
        private readonly wire: Wire,
        readonly canvas: HTMLCanvasElement,
    ) {
        this.control();
    }

    static async open(at: HTMLElement, width: number, height: number): Promise<Picture> {
        const { default: RFB } = await import("@novnc/novnc");
        const wire = {
            binaryType: "arraybuffer", protocol: "", readyState: "open",
            send: (() => {}) as Wire["send"], onopen: null, onmessage: null, onclose: null as ((e: object) => void) | null, onerror: null,
            // Later, as that of a WebSocket.
            close: () => queueMicrotask(() => wire.onclose?.({ code: 1000, reason: "" })),
        };
        const rfb = new RFB(at, wire as unknown as WebSocket);
        rfb.scaleViewport = true;
        const picture = new Picture(rfb, wire, at.querySelector("canvas")!);
        const connected = new Promise((done) => rfb.addEventListener("connect", done));
        picture.show(new TextEncoder().encode("RFB 003.008\n"));
        picture.show(new Uint8Array([1, 1]));
        picture.show(new Uint8Array(4));
        const init = new Uint8Array(24);
        const view = new DataView(init.buffer);
        view.setUint16(0, width);
        view.setUint16(2, height);
        init.set(PIXELS, 4);
        picture.show(init);
        await connected;
        picture.show(new Uint8Array(OPENS_ZRLE));
        return picture;
    }

    show(message: Uint8Array) {
        this.wire.onmessage?.({ data: message.slice().buffer });
    }

    /** Waits until all that was shown is painted. */
    async painted(): Promise<void> {
        const { _sock: sock, _display: display } = this.rfb;
        while (sock._rQi < sock._rQlen || display.pending()) await new Promise((done) => setTimeout(done, 1));
    }

    /** Sends what is typed and clicked in it as messages of RFB, or nothing any more. */
    control(to?: (message: Uint8Array<ArrayBuffer>) => void) {
        this.wire.send = (message) => {
            if (INPUT.has(message[0]!)) to?.(message.slice());
        };
        this.rfb.viewOnly = !to;
        // noVNC catches the mouse of the whole page at a click, viewOnly or not.
        this.canvas.style.pointerEvents = to ? "" : "none";
    }

    close() {
        this.rfb.disconnect();
    }
}

/** The messages of one update for guests: internal/rfb/feed.go. */
export function updateOf(plain: Uint8Array): Uint8Array[] {
    const view = new DataView(plain.buffer, plain.byteOffset, plain.byteLength);
    const out: Uint8Array[] = [];
    for (let at = 0; at < plain.length; ) {
        const end = at + 4 + view.getUint32(at, true);
        out.push(plain.subarray(at + 4, end));
        at = end;
    }
    return out;
}

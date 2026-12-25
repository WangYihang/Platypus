import init, { Client, type Pointer } from "./rdp/client";
import wasm from "./rdp/client_bg.wasm?url";
import { Controls } from "./rdpControls";
import { typed } from "./rdpInput";
import { type Credentials, type Desktop, type Events, type Viewer, socketFor } from "./viewer";

const CERTIFICATE = "desktop_certificate: ";

/** Shows a desktop in an element. The password goes to the host encrypted, see
 *  docs/design/remote-desktop.md. */
export async function openRDP(at: HTMLElement, desktop: Desktop, on: Events): Promise<Viewer> {
    await init({ module_or_path: wasm });
    const canvas = document.createElement("canvas");
    canvas.tabIndex = 0;
    canvas.className = "size-full object-contain outline-none";
    at.append(canvas);
    const input = new Controls(canvas);
    let shown: Shown | undefined;
    let closed = false;

    // Without a certificate that is known, the server ends before the sign-in.
    function connect(credentials: Credentials, certificate?: string) {
        shown = new Shown(canvas, input, credentials, socketFor(desktop, on, certificate), on.onOpen, (reason) => {
            if (closed) return;
            const [what, sha256] = reason.startsWith(CERTIFICATE) ? reason.slice(CERTIFICATE.length).split(":") : [];
            if (!sha256) return on.onEnd(reason);
            on.onCertificate({ changed: what === "changed", sha256 }, () => connect(credentials, sha256));
        });
    }
    on.onSignIn(["username", "password"], connect);
    return {
        close: () => {
            closed = true;
            shown?.close();
        },
        focus: () => canvas.focus(),
        // i18n-ignore: codes of a KeyboardEvent
        ctrlAltDel: () => input.press("ControlLeft", "AltLeft", "Delete"),
        type: (text) => {
            const events = typed(text);
            input.send(events);
            return events.length;
        },
    };
}

/** CORP\ann is the user ann of the domain CORP. */
export function userAndDomain(name: string): [user: string, domain: string] {
    const at = name.indexOf("\\");
    return at < 0 ? [name, ""] : [name.slice(at + 1), name.slice(0, at)];
}

/** The size that the desktop gets: that of the place for it, which is hidden so far. */
function sizeFor(canvas: HTMLElement): [width: number, height: number] {
    let place: HTMLElement | null = canvas;
    while (place && !place.clientWidth) place = place.parentElement;
    const width = Math.min(Math.max(place?.clientWidth ?? 0, 800), 1920);
    const height = Math.min(Math.max(window.innerHeight * 0.7, 600), 1200);
    return [width & ~3, height & ~3];
}

/** One connection. */
class Shown {
    private readonly client: Client;
    private readonly context: CanvasRenderingContext2D;
    private open = false;
    private ended = false;
    private failed = false;

    constructor(
        private readonly canvas: HTMLCanvasElement,
        private readonly input: Controls,
        { username, password }: Credentials,
        private readonly socket: WebSocket,
        private readonly onOpen: () => void,
        private readonly onEnd: (reason: string) => void,
    ) {
        this.context = canvas.getContext("2d", { alpha: false })!;
        this.client = new Client(...userAndDomain(username), password, ...sizeFor(canvas));
        socket.binaryType = "arraybuffer";
        socket.addEventListener("open", () => this.answer());
        socket.addEventListener("message", (e: MessageEvent<ArrayBuffer>) => this.read(new Uint8Array(e.data)));
        socket.addEventListener("close", (e) => this.end(e.reason));
    }

    close() {
        this.ended = true;
        this.input.to = undefined;
        this.socket.close();
    }

    private end(reason: string) {
        if (this.ended) return;
        this.close();
        this.onEnd(reason);
    }

    private answer() {
        const out = this.client.take_output();
        if (out.length > 0) this.socket.send(out as Uint8Array<ArrayBuffer>);
    }

    private read(data: Uint8Array) {
        if (this.ended || this.failed) return;
        try {
            this.client.feed(data);
            this.answer();
            this.draw();
        } catch (e) {
            // The server may be about to say why.
            this.failed = true;
            setTimeout(() => this.end(`desktop_failed: ${String(e)}`), 1000);
        }
    }

    private draw() {
        const [width, height] = this.client.size();
        if (!width || !height) return;
        if (this.canvas.width !== width || this.canvas.height !== height) Object.assign(this.canvas, { width, height });
        const changes = this.client.take_changes();
        for (let i = 0; i < changes.length; i += 4) {
            const [x, y, w, h] = changes.subarray(i, i + 4) as unknown as [number, number, number, number];
            const pixels = new Uint8ClampedArray(this.client.pixels(x, y, w, h));
            this.context.putImageData(new ImageData(pixels, w, h), x, y);
        }
        const pointer = this.client.take_pointer();
        if (pointer) this.canvas.style.cursor = cursor(pointer);
        if (this.open) return;
        this.open = true;
        this.input.to = (message) => this.socket.send(message);
        this.onOpen();
    }
}

function cursor(pointer: Pointer): string {
    if (pointer.hidden) return "none";
    if (!pointer.width) return "default";
    const picture = document.createElement("canvas");
    Object.assign(picture, { width: pointer.width, height: pointer.height });
    picture.getContext("2d")!.putImageData(new ImageData(new Uint8ClampedArray(pointer.pixels()), pointer.width, pointer.height), 0, 0);
    return `url(${picture.toDataURL()}) ${pointer.x} ${pointer.y}, default`;
}

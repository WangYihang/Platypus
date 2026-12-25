import * as net from "node:net";

import { BACKEND_HOST, BACKEND_PORT } from "./env";

/** A TCP line to the server that is slow and can be cut. */
export interface Line {
    url: string;
    port: number;
    /** What the server sends, in bytes a second. */
    down: (bytesPerSecond: number) => void;
    /** Bytes the browser sent over it so far, all connections together. */
    sent: () => number;
    /** Bytes that came from the server so far. */
    received: () => number;
    /** Resets every connection, and new ones for as long. */
    cut: (ms: number) => Promise<void>;
    close: () => void;
}

export async function openLine(bytesPerSecond = Infinity): Promise<Line> {
    const open = new Set<net.Socket>();
    let sent = 0;
    let received = 0;
    let isCut = false;
    let down = Infinity;
    const server = net.createServer((browser) => {
        if (isCut) return browser.resetAndDestroy();
        const backend = net.connect(BACKEND_PORT, BACKEND_HOST);
        const end = () => {
            for (const s of [browser, backend]) {
                open.delete(s);
                s.destroy();
            }
        };
        for (const s of [browser, backend]) {
            open.add(s);
            s.on("error", end).on("close", end);
        }
        backend.on("data", (chunk) => {
            received += chunk.length;
            browser.write(chunk);
            if (down === Infinity) return;
            backend.pause();
            setTimeout(() => backend.resume(), (chunk.length / down) * 1000);
        });
        browser.on("data", (chunk) => {
            sent += chunk.length;
            backend.write(chunk);
            if (bytesPerSecond === Infinity) return;
            browser.pause();
            setTimeout(() => browser.resume(), (chunk.length / bytesPerSecond) * 1000);
        });
    });
    await new Promise<void>((resolve) => server.listen(0, BACKEND_HOST, resolve));
    const { port } = server.address() as net.AddressInfo;
    return {
        url: `https://${BACKEND_HOST}:${port}`,
        port,
        down: (rate) => (down = rate),
        sent: () => sent,
        received: () => received,
        async cut(ms) {
            isCut = true;
            for (const s of open) s.resetAndDestroy();
            await new Promise((r) => setTimeout(r, ms));
            isCut = false;
        },
        close() {
            for (const s of open) s.destroy();
            server.close();
        },
    };
}

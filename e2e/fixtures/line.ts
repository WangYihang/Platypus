import * as net from "node:net";

import { BACKEND_HOST, BACKEND_PORT } from "./env";

/** A TCP line to the server that is slow and can be cut. */
export interface Line {
    url: string;
    /** Bytes the browser sent over it so far, all connections together. */
    sent: () => number;
    /** Resets every connection, and new ones for as long. */
    cut: (ms: number) => Promise<void>;
    close: () => void;
}

export async function openLine(bytesPerSecond: number): Promise<Line> {
    const open = new Set<net.Socket>();
    let sent = 0;
    let isCut = false;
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
        backend.pipe(browser);
        browser.on("data", (chunk) => {
            sent += chunk.length;
            backend.write(chunk);
            browser.pause();
            setTimeout(() => browser.resume(), (chunk.length / bytesPerSecond) * 1000);
        });
    });
    await new Promise<void>((resolve) => server.listen(0, BACKEND_HOST, resolve));
    return {
        url: `https://${BACKEND_HOST}:${(server.address() as net.AddressInfo).port}`,
        sent: () => sent,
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

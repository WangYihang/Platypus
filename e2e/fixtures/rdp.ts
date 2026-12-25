import { execFileSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { type AddressInfo, type Server, type Socket, createServer } from "node:net";
import * as os from "node:os";
import * as path from "node:path";
import { TLSSocket } from "node:tls";

// A Windows as far as its sign-in: it takes the first message and TLS, and then
// says that the account is locked.

/** "Use Network Level Authentication". */
const CONFIRM = Buffer.from("030000130ed000000000000200080002000000", "hex");
/** A TSRequest of version 6 whose error is 0xc0000234. */
const LOCKED = Buffer.from("300da003020106a4060204c0000234", "hex");

function certificate(): { key: Buffer; cert: Buffer } {
    const dir = mkdtempSync(path.join(os.tmpdir(), "platypus-rdp-"));
    try {
        const [key, cert] = [path.join(dir, "key"), path.join(dir, "cert")];
        const args = ["-newkey", "rsa:2048", "-nodes", "-subj", "/CN=windows", "-days", "2", "-keyout", key, "-out", cert];
        execFileSync("openssl", ["req", "-x509", ...args], { stdio: "ignore" });
        return { key: readFileSync(key), cert: readFileSync(cert) };
    } finally {
        rmSync(dir, { recursive: true });
    }
}

export class LockedWindows {
    private readonly server: Server;
    private readonly open = new Set<Socket>();

    constructor() {
        const own = certificate();
        this.server = createServer((socket) => {
            this.open.add(socket);
            socket.on("error", () => {});
            socket.once("data", () => {
                socket.write(CONFIRM);
                const inside = new TLSSocket(socket, { isServer: true, ...own });
                inside.on("error", () => {});
                inside.once("data", () => inside.write(LOCKED));
            });
        });
    }

    async listen(): Promise<number> {
        this.server.listen(0, "127.0.0.1");
        await new Promise((ok) => this.server.once("listening", ok));
        return (this.server.address() as AddressInfo).port;
    }

    close() {
        for (const socket of this.open) socket.destroy();
        this.server.close();
    }
}

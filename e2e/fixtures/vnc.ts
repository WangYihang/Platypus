import { type AddressInfo, type Server, type Socket, createServer } from "node:net";

// A desktop as VNC shows it: one red picture behind a password, which takes any.
// It keeps the keys that were pressed.

const WIDTH = 320;
const HEIGHT = 200;

const u16 = (...n: number[]) => Buffer.concat(n.map((v) => Buffer.from([v >> 8, v & 255])));
const u32 = (n: number) => Buffer.from([n >>> 24, (n >> 16) & 255, (n >> 8) & 255, n & 255]);

const HELLO = Buffer.from("RFB 003.008\n");
const INIT = Buffer.concat([u16(WIDTH, HEIGHT), Buffer.alloc(16), u32(4), Buffer.from("fake")]);
const RED = Buffer.concat([
    Buffer.from([0, 0]),
    u16(1, 0, 0, WIDTH, HEIGHT),
    u32(0),
    Buffer.concat(Array.from({ length: WIDTH * HEIGHT }, () => Buffer.from([255, 0, 0, 0]))),
]);

/** Reads from a socket as many bytes as are asked for. */
async function* bytesOf(socket: Socket): AsyncGenerator<Buffer, void, number> {
    let have = Buffer.alloc(0);
    let want = yield have;
    for await (const chunk of socket) {
        have = Buffer.concat([have, chunk as Buffer]);
        while (have.length >= want) {
            const part = have.subarray(0, want);
            have = have.subarray(want);
            want = yield part;
        }
    }
}

export class FakeVNC {
    /** The keysyms that were pressed. */
    readonly keys: number[] = [];
    private readonly server: Server;
    private readonly open = new Set<Socket>();

    constructor() {
        this.server = createServer((socket) => {
            this.open.add(socket);
            socket.on("error", () => {});
            socket.on("close", () => this.open.delete(socket));
            this.serve(socket).catch(() => {}); // the connection was cut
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

    private async serve(socket: Socket) {
        const input = bytesOf(socket);
        await input.next();
        const read = async (n: number) => (await input.next(n)).value;
        socket.write(HELLO);
        await read(HELLO.length);
        socket.write(Buffer.from([1, 2]));
        await read(1);
        socket.write(Buffer.alloc(16, 7)); // the challenge
        await read(16);
        socket.write(u32(0));
        await read(1);
        socket.write(INIT);
        let shown = false;
        for (;;) {
            const kind = await read(1);
            if (!kind) return;
            switch (kind[0]) {
                case 0:
                    await read(19);
                    break;
                case 2:
                    await read(4 * ((await read(3)) as Buffer).readUInt16BE(1));
                    break;
                case 3:
                    await read(9);
                    if (!shown) socket.write(RED);
                    shown = true;
                    break;
                case 4: {
                    const key = (await read(7)) as Buffer;
                    if (key[0] === 1) this.keys.push(key.readUInt32BE(3));
                    break;
                }
                case 5:
                    await read(5);
                    break;
                default:
                    socket.destroy(new Error(`unexpected message ${kind[0]}`));
                    return;
            }
        }
    }
}

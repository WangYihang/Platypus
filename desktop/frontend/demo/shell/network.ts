import { connections } from "../api/plugins";
import { listeners } from "../api/listeners";
import { baseMAC } from "../world/address";
import type { Host } from "../world/host";
import { hash } from "../world/random";
import { fleet } from "../world/world";
import { type Command, type Commands, Failure, columns, options, pause } from "./command";

const ip: Command = {
    help: "show the addresses and routes (ip a, ip r)",
    run(c) {
        const what = c.args.find((a) => !a.startsWith("-")) ?? "";
        const address = c.host.facts.ip;
        const net = address.slice(0, address.lastIndexOf("."));
        if (what && "route".startsWith(what)) return c.out(`default via ${net}.1 dev eth0 proto static\n${net}.0/24 dev eth0 proto kernel scope link src ${address}\n`);
        if (!what || !("address".startsWith(what) || what === "link")) throw new Failure(`Object "${what}" is not part of the demo; it has address, link and route`);
        const inet = (text: string) => (what === "link" ? "" : `    inet ${text}\n`);
        c.out(`1: lo: <LOOPBACK,UP,LOWER_UP> mtu 65536 state UNKNOWN\n    link/loopback 00:00:00:00:00:00\n${inet("127.0.0.1/8 scope host lo")}`);
        c.out(`2: eth0: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1500 state UP\n    link/ether ${baseMAC(c.host)}\n${inet(`${address}/24 scope global eth0`)}`);
    },
};

const ss: Command = {
    help: "show the ports (-tlnp) and connections (-tn)",
    run(c) {
        const { has } = options(c.args, "t u l n p a e s listening");
        const process = (name: string, pid: number) => (has("p") ? [`users:(("${name}",pid=${pid}))`] : []);
        const waiting = has("l", "a", "listening") ? listeners(c.host).map((l) => ["LISTEN", "0", "4096", `${l.address}:${l.port}`, "0.0.0.0:*", ...process(l.owners[0]!.name, l.owners[0]!.pid)]) : [];
        const open = has("l", "listening") ? [] : connections(c.host).map((x) => ["ESTAB", "0", "0", `${x.localAddr}:${x.localPort}`, `${x.peerAddr}:${x.peerPort}`, ...process(x.process, x.pid)]);
        c.out(columns([["State", "Recv-Q", "Send-Q", "Local Address:Port", "Peer Address:Port", ...(has("p") ? ["Process"] : [])], ...waiting, ...open], [1, 2]));
    },
};

const ping: Command = {
    help: "ask another host of the demo whether it is there (-c 3)",
    async run(c) {
        const { value, rest } = options(c.args, "c: W: i: n q");
        const [name = ""] = rest;
        const other = fleet.find((h) => h.facts.name === name || h.facts.ip === name);
        if (!other) throw new Failure(`${name}: Name or service not known`, 2);
        const { ip: address, latency } = other.facts;
        c.out(`PING ${name} (${address}) 56(84) bytes of data.\n`);
        const count = Number(value("c") ?? 1000);
        let sent = 0;
        let stopped = false;
        while (sent < count && !stopped) {
            sent++;
            const time = Math.abs(latency - c.host.facts.latency) + 0.3 + hash(sent, latency) * 0.4;
            if (other.online) c.out(`64 bytes from ${address}: icmp_seq=${sent} ttl=60 time=${time.toFixed(2)} ms\n`);
            if (sent < count) stopped = await pause(1000, c.signal);
        }
        c.out(`\n--- ${name} ping statistics ---\n${sent} packets transmitted, ${other.online ? sent : 0} received, ${other.online ? 0 : 100}% packet loss\n`);
        return other.online ? 0 : 1;
    },
};

const version = (image: string) => image.split(":").pop()!;
/** What the services of the shop answer, by the port on the host. */
const ANSWERS: Record<number, Record<string, (h: Host) => string>> = {
    3000: { "/version": (h) => `{"version":"${version(h.containers.find((c) => c.name === "shop")!.image)}"}\n`, "/": () => "<!doctype html><title>Bicycle parts</title>\n" },
    8080: { "/health": () => '{"status":"ok"}\n' },
};

const curl: Command = {
    help: "ask a service on this host (-s, -I): http://127.0.0.1:3000/version on web-01",
    run(c) {
        const { has, rest } = options(c.args, "s S f I L");
        const [, name = "", port = 80, path = "/"] = /^(?:https?:\/\/)?([^:/]+)(?::(\d+))?(\/.*)?$/.exec(rest[0] ?? "") ?? [];
        if (!name) throw new Failure("try 'curl --help' for more information", 2);
        if (!["127.0.0.1", "localhost", c.host.facts.ip].includes(name)) throw new Failure(`(6) Could not resolve host: ${name}. The demo has no network`, 6);
        if (!listeners(c.host).some((l) => l.port === Number(port))) throw new Failure(`(7) Failed to connect to ${name} port ${port}: Connection refused`, 7);
        const answer = ANSWERS[Number(port)]?.[path]?.(c.host);
        if (has("I")) return c.out(`HTTP/1.1 ${answer ? "200 OK" : "404 Not Found"}\nContent-Length: ${answer?.length ?? 0}\n\n`);
        c.out(answer ?? "404 page not found\n");
    },
};

export const networkCommands: Commands = { ip, ss, ping, curl };

import { listeners } from "../api/listeners";
import { baseMAC, networkOf } from "../world/address";
import { BREW, BUILD } from "../world/systems/darwin";
import { type Commands, Failure, columns } from "./command";

/** What a Mac has in place of commands of Linux. */
export const macCommands: Commands = {
    sw_vers: { help: "say the version of macOS", run: (c) => c.out(`ProductName:\t\tmacOS\nProductVersion:\t\t${c.host.facts.system.version}\nBuildVersion:\t\t${BUILD}\n`) },
    launchctl: {
        help: "list the jobs of the system (list)",
        run(c) {
            if (c.args[0] !== "list") throw new Failure("in the demo only: launchctl list. The page Services starts and stops them.");
            c.out(`PID\tStatus\tLabel\n${c.host.services.map((s) => `${s.pid ?? "-"}\t0\t${s.name}\n`).join("")}`);
        },
    },
    brew: {
        help: "list the packages (list, outdated)",
        run(c) {
            if (c.args[0] === "list") return c.out(BREW.map(([name, version]) => `${name} ${version}\n`).join(""));
            if (c.args[0] === "outdated") return c.out(BREW.filter((p) => p[2]).map(([name, version, next]) => `${name} (${version}) < ${next}\n`).join(""));
            throw new Failure("in the demo only: brew list, brew outdated");
        },
    },
    ifconfig: {
        help: "show the network",
        run: (c) => c.out(`lo0: flags=8049<UP,LOOPBACK,RUNNING,MULTICAST> mtu 16384\n\tinet 127.0.0.1 netmask 0xff000000\nen0: flags=8863<UP,BROADCAST,SMART,RUNNING,SIMPLEX,MULTICAST> mtu 1500\n\tether ${baseMAC(c.host)}\n\tinet ${c.host.facts.ip} netmask 0xffffff00 broadcast ${networkOf(c.host.facts.ip)}.255\n\tstatus: active\n`),
    },
    netstat: { help: "list the ports that wait", run: (c) => c.out(columns([["Proto", "Local Address", "State"], ...listeners(c.host).map((l) => [`${l.protocol}4`, `*.${l.port}`, "LISTEN"])])) },
};

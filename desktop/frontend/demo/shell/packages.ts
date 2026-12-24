import { changed } from "../world/changes";
import { cronOf } from "../world/cron";
import { RULES } from "../world/firewall";
import { type Package, packagesOf, pending } from "../world/packages";
import { type Command, type Commands, type Context, Failure, columns, pause } from "./command";

const isRocky = (c: Context) => c.host.facts.system.family === "rhel";
const suite = (p: Package) => p.from ?? "now";

/** Of the family of the host; the others say what bash says. */
const only = (rocky: boolean, command: Command): Command => ({
    ...command,
    run: (c) => {
        if (isRocky(c) !== rocky) throw new Failure(`not there: this host has ${rocky ? "apt and dpkg" : "dnf and rpm"}`, 127);
        return command.run(c);
    },
});

const listed = (c: Context, name: string | undefined) => packagesOf(c.host).filter((p) => !name || p.name === name);

/** Installs what is newer. A kernel stays: it would need the restart that the demo has not. */
async function upgrade(c: Context) {
    const all = pending(c.host).filter((p) => !p.name.startsWith("linux-image"));
    const kept = pending(c.host).length - all.length;
    if (kept > 0) c.out("The kernel is kept back: the demo cannot restart a host.\n");
    c.out(`${all.length} upgraded, 0 newly installed, 0 to remove and ${kept} not upgraded.\n`);
    for (const p of all) {
        if (await pause(40, c.signal)) return 130;
        c.out(`Setting up ${p.name} (${p.next}) ...\n`);
        Object.assign(p, { version: p.next, next: undefined, from: undefined, security: false });
        changed();
    }
}

const notHere = (c: Context) => new Failure(`${c.args[0] ?? "this"} is not part of the demo`);

const apt: Command = {
    help: "list the packages (list --installed, --upgradable), or install what is newer (upgrade)",
    run(c) {
        const [asked, how] = c.args.filter((a) => a !== "-y");
        if (asked === "update") return c.out(`Reading package lists... Done\n${pending(c.host).length} packages can be upgraded. Run 'apt list --upgradable' to see them.\n`);
        if (asked === "upgrade" || asked === "full-upgrade") return upgrade(c);
        if (asked !== "list") throw notHere(c);
        const newer = how === "--upgradable";
        c.out(`Listing... Done\n${(newer ? pending(c.host) : packagesOf(c.host)).map((p) => (newer ? `${p.name}/${suite(p)} ${p.next} ${p.arch} [upgradable from: ${p.version}]` : `${p.name}/${suite(p)} ${p.version} ${p.arch} [installed]`)).join("\n")}\n`);
    },
};

const dpkg: Command = {
    help: "list the packages (-l)",
    run(c) {
        if (c.args[0] !== "-l") throw notHere(c);
        const found = listed(c, c.args[1]);
        if (found.length === 0) throw new Failure(`no packages found matching ${c.args[1]}`);
        c.out(columns([["||/", "Name", "Version", "Architecture"], ...found.map((p) => ["ii ", p.name, p.version, p.arch])]));
    },
};

const rpm: Command = {
    help: "list the packages (-qa), or ask for one (-q)",
    run(c) {
        if (!/^-qa?$/.test(c.args[0] ?? "")) throw notHere(c);
        const found = listed(c, c.args[1]);
        if (found.length === 0) throw new Failure(`package ${c.args[1]} is not installed`);
        c.out(found.map((p) => `${p.name}-${p.version}.${p.arch}\n`).join(""));
    },
};

const dnf: Command = {
    help: "list what is newer (check-update), or install it (upgrade)",
    run(c) {
        const [asked] = c.args.filter((a) => a !== "-y");
        if (asked === "upgrade" || asked === "update") return upgrade(c);
        if (asked !== "check-update") throw notHere(c);
        c.out(columns(pending(c.host).map((p) => [`${p.name}.${p.arch}`, p.next!, suite(p)])));
        return pending(c.host).length > 0 ? 100 : 0;
    },
};

const crontab: Command = {
    help: "list your scheduled tasks (-l)",
    run(c) {
        if (c.args[0] !== "-l") throw notHere(c);
        const elsewhere = [...new Set(cronOf(c.host).map((j) => j.path))].join(", ");
        throw new Failure(`no crontab for root. Those of the system are in ${elsewhere}`);
    },
};

const nft: Command = {
    help: "show the rules of the firewall (list ruleset)",
    run: (c) => (c.args.join(" ") === "list ruleset" ? c.run(["sed", "-n", "/^table/,$p", RULES]) : Promise.reject(notHere(c))),
};

export const packageCommands: Commands = { apt: only(false, apt), "apt-get": only(false, apt), dpkg: only(false, dpkg), rpm: only(true, rpm), dnf: only(true, dnf), crontab, nft };

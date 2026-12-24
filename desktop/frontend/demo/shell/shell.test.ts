import { describe, expect, it } from "vitest";

import "../worlds/shop/open";

import { newFleet } from "../world/world";
import { OLD_BACKUP } from "../worlds/shop/roles";
import { complete } from "./complete";
import { Shell } from "./shell";

const never = new AbortController().signal;

function shellOn(name: string) {
    let output = "";
    const host = newFleet().find((h) => h.facts.name === name)!;
    const shell = new Shell(host, { write: (text) => (output += text), columns: 0 });
    const run = async (line: string) => {
        output = "";
        await shell.run(line, never);
        return output;
    };
    return { host, shell, run };
}

describe("the story of files-01", () => {
    it("shows the full disk, leads to the old backup and frees its space", async () => {
        const { host, run } = shellOn("files-01");
        expect(await run("df -h /srv")).toBe("Filesystem Size Used Avail Use% Mounted on\n/dev/vdb1  500G 493G  7.6G  99% /srv\n");
        expect(await run("du -h -d 1 /srv | sort -rh")).toBe("491G\t/srv\n285G\t/srv/share\n207G\t/srv/backup\n");
        expect(await run("find /srv -size +100G")).toBe(`${OLD_BACKUP}\n`);
        expect(await run("systemctl start backup; echo $?")).toContain("Job for backup.service failed");

        const [disk] = host.files.disks.filter((d) => d.mountpoint === "/srv");
        const [before, backup] = [host.files.used(disk!), host.files.size(OLD_BACKUP)];
        expect(await run("rm /srv/backup/old/*.tar.gz && df -h /srv")).toContain(" 69% /srv");
        expect(before - host.files.used(disk!)).toBe(backup);
        expect(await run("systemctl start backup && systemctl is-active backup")).toBe("inactive\n");
        expect(await run("journalctl -u backup -n 1")).toContain("Deactivated successfully");
    });
});

describe("the language", () => {
    const cases: [string, string][] = [
        ["echo a  b 'c  d' \"e $USER\" '$USER'", "a b c  d e root $USER\n"],
        ["false && echo no || echo yes; echo $?", "yes\n0\n"],
        ["echo one > f; echo two >> f; cat f; wc -l < f", "one\ntwo\n2\n"],
        ["cat nothing 2>/dev/null; echo $?", "1\n"],
        ["cat nothing 2>&1 | wc -l", "1\n"],
        ["printf", "bash: printf: command not found\n"],
        ["cat /etc/passwd | grep nologin | cut -d: -f1 | sort | head -2", "_apt\n_rpc\n"],
        ["X=7; echo $X${X}", "77\n"],
        ["cd /etc; ls *.conf", "nftables.conf\nresolv.conf\n"],
        ["echo '*' \\* nothing*", "* * nothing*\n"],
        ["echo a; # a remark", "a\n"],
        ["echo 'a b a' | sed 's/a/c/'", "c b a\n"],
        ["echo 'a b a' | sed -E 's/(a) (b)/\\2 [&]/g'", "b [a b] a\n"],
        ["cat /etc/passwd | sed -n '1p;$p' | wc -l", "2\n"],
        ["echo one > f; echo two >> f; sed -i '/one/d;s|two|2|' f; cat f", "2\n"],
        ["echo |", "bash: syntax error near unexpected token `newline'\n"],
        ["echo 'open", "bash: unexpected end of line while looking for matching `''\n"],
        ["cat nothing > /tmp/x; ls -A /tmp", "cat: nothing: No such file or directory\nx\n"],
        ["mkdir -p a/b && touch a/b/c && rmdir a; rm a; rm -r a; ls", "rmdir: failed to remove 'a': Directory not empty\nrm: cannot remove 'a': Is a directory\n"],
        ["rm -rf /", "rm: it is dangerous to operate recursively on '/'\n"],
        ["rm -rf /srv", "rm: cannot remove '/srv': Device or resource busy\n"],
        ["toString", "bash: toString: command not found\n"],
    ];
    it.each(cases)("%s", async (line, output) => {
        expect(await shellOn("files-01").run(line)).toBe(output);
    });
});

describe("the system", () => {
    it("has one truth for a service, its process and its port", async () => {
        const { run } = shellOn("web-01");
        const pid = (await run("pgrep nginx")).split("\n")[0]!;
        expect(await run("ss -tlnp | grep :443")).toContain(`pid=${pid}`);
        await run(`kill ${pid}`);
        expect(await run("systemctl is-active nginx; ss -tln | grep -c :443; ps aux | grep nginx | grep -vc grep")).toBe("inactive\n0\n0\n");
    });

    it("keeps the agent that the terminal runs in", async () => {
        const { run } = shellOn("web-01");
        expect(await run("systemctl stop platypus-agent; pkill platypus; systemctl is-active platypus-agent")).toMatch(/needs its agent[^]*needs its agent\nactive\n$/);
    });

    it("runs every command without a fault", async () => {
        const { shell, run } = shellOn("api-01");
        const { commands } = await import("./commands");
        for (const name of Object.keys(commands).filter((n) => n !== "exit")) await run(name);
        expect(shell.ended).toBe(false);
        expect(await run("help")).toContain("  journalctl ");
    });
});

describe("completion", () => {
    const { shell } = shellOn("files-01");
    it.each([
        ["jour", ["journalctl "]],
        ["cd /sr", ["/srv/"]],
        ["ls /srv/backup/o", ["/srv/backup/old/"]],
        ["df -h | gre", ["grep "]],
        ["systemctl status ba", ["backup.service "]],
        ["cat /srv/backup/R", ["/srv/backup/README.txt "]],
    ])("%s", (line, choices) => {
        expect(complete(shell, line).choices).toEqual(choices);
    });
});

// PostgreSQL as the packages of a distribution set it up, with a dump for each of the last nights.

import type { Role, Talk } from "../contract";
import type { Host } from "../host";
import { dateOf, local, zone } from "../host_clock";
import { hash } from "../random";
import { BACKUP_TAKES } from "../rhythm";
import { plant, withMeta } from "../spec";
import { GB, MB, MINUTE, OPENED } from "../time";
import { night } from "./backup";

interface Paths {
    program: string;
    home: string;
    data: string;
    /** The file of the log, below the home on dnf. */
    log: string;
}
export const PGDG: Paths = { program: "/usr/lib/postgresql/17/bin/postgres", home: "/var/lib/postgresql", data: "17/main", log: "/var/log/postgresql/postgresql-17-main.log" };
export const PGSQL: Paths = { program: "/usr/bin/postgres", home: "/var/lib/pgsql", data: "data", log: "/var/lib/pgsql/data/log/postgresql.log" };

interface Database {
    name: string;
    /** Where the program is that uses it, and the ports of its connections. */
    from: string;
    clients: number[];
    size: number;
    /** Of one dump. */
    dump: number;
    /** The address of its replica, or of the server that it is a replica of. */
    replica?: string;
    primary?: string;
}

/** The file of the log that a replica applies. */
const WAL = "000000010000004B0000001C";

export function postgres(host: Host, { program, home, data, log }: Paths, { name, from, clients, size, dump, replica, primary }: Database) {
    const process = (what: string, cpu: number, memory: number) => ({ command: `postgres: ${what}`, user: "postgres", cpu, memory, threads: 1 });
    // Their address is where the page Databases reads the replication from.
    const workers = primary ? [process("checkpointer", 0.9, 2.8 * GB), process("background writer", 0.4, 2.2 * GB), process(`startup recovering ${WAL}`, 1.9, 1.7 * GB), process(`walreceiver streaming from ${primary}`, 0.7, 14 * MB)] : [
        process("checkpointer", 1.4, 3.1 * GB), process("background writer", 0.6, 2.4 * GB), process("walwriter", 0.8, 21 * MB), process("autovacuum launcher", 0.02, 9 * MB), process("logical replication launcher", 0.01, 8 * MB),
        ...(replica ? [process(`walsender replicator ${replica}(48122) streaming`, 0.6, 12 * MB)] : []),
        ...clients.map((port, i) => process(`${name} ${name} ${from}(${port}) idle`, 9.5 - i, (0.61 - 0.03 * i) * GB)),
    ];
    const version = data === "data" ? "15" : "17";
    host.add({ name: "postgresql.service", description: host.rpm ? "PostgreSQL database server" : "PostgreSQL RDBMS", program: { command: `${program} -D ${home}/${data}`, user: "postgres", cpu: 0.1, memory: 212 * MB, threads: 1, workers }, ports: [{ port: 5432 }] });
    const own = { owner: "postgres", days: 0, mode: 0o750 };
    plant(host.files, `${home}/${data}`, withMeta(own, { base: { [name]: size, postgres: 7.6 * MB }, pg_wal: { segments: 4.1 * GB }, PG_VERSION: `${version}\n` }));
    plant(host.files, `${home}/backup`, withMeta({ ...own, days: undefined }, {}));
    host.files.dir(home).owner = "postgres";
    plant(host.files, log, withMeta({ owner: "postgres", days: 0 }, ""));
    // Three dumps are kept; the last one is of the night that is over.
    for (const before of [2, 1, 0]) {
        const at = night(before) + BACKUP_TAKES - Math.floor(240 * hash(host.seed, before, 91));
        if (at < OPENED) host.files.put(`${home}/backup/${name}-${dateOf(at)}.dump`, { kind: "file", size: Math.round((dump - before * 0.04 + 0.01 * hash(host.seed, before, 92)) * GB), mode: 0o640, owner: "postgres", mtime: at });
    }
    plant(host.files, "/etc/cron.d", { [`backup-${name}`]: `30 2 * * * postgres /usr/local/bin/backup-${name} ${home}/backup\n` });
    plant(host.files, "/usr/local/bin", { [`backup-${name}`]: withMeta({ mode: 0o755 }, `#!/bin/sh\nset -e\npg_dump --format=custom --file="$1/${name}-$(date +%F).dump" ${name}\nls -1t "$1"/${name}-*.dump | tail -n +4 | xargs -r rm --\n`) });
    diskFailed(host);
}

/** What the kernel said when a disk of the RAID went away. */
function diskFailed(host: Host) {
    const at = host.facts.hardware?.diskFailed;
    if (!at) return;
    host.log("kernel", "nvme nvme1: Device not ready; aborting reset, CSTS=0x1", 3, at - 4);
    host.log("kernel", "md/raid1:md0: Disk failure on nvme1n1p2, disabling device.", 2, at);
    host.log("kernel", "md/raid1:md0: Operation continuing on 1 devices.", 2, at);
}

/** What a role needs beside its build. */
export const postgresRole = ({ home, log }: Paths, name: string, account: [uid: number, gid: number]): Omit<Role, "build"> => ({
    talks: [checkpoints(log)], nightly: { command: `pg_dump --format=custom ${name}`, user: "postgres" }, accounts: [["postgres", ...account, "PostgreSQL administrator", home, "/bin/bash"]],
    looks: ["sudo -u postgres psql -c 'select count(*) from pg_stat_activity'", "sudo -u postgres psql -l", `df -h ${home}`, `sudo tail -n 50 ${log}`],
});

const checkpoints = (file: string): Talk => ({
    by: "postgresql", file, every: 5 * MINUTE, steady: true,
    say: ({ at, pick }) => `${local(at)} ${zone()} [871] LOG:  checkpoint complete: wrote ${900 + Math.floor(pick(7) * 5200)} buffers (${(0.2 + pick(8)).toFixed(1)}%); 0 WAL file(s) added, 0 removed, ${1 + Math.floor(pick(9) * 4)} recycled`,
});

export const RAID_SEEN = {
    status: "Personalities : [raid1]\nmd0 : active raid1 nvme0n1p2[0]\n      488253440 blocks super 1.2 [2/1] [U_]\n      bitmap: 3/4 pages [12KB], 65536KB chunk\n\nunused devices: <none>\n",
    detail: "      Raid Devices : 2\n     Total Devices : 1\n             State : clean, degraded\n    Active Devices : 1\n",
};

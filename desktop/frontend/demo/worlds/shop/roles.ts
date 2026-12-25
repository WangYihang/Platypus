// What each kind of host does: its services, containers and files.

import { plantBackup } from "../../world/parts/backup";
import { customer, onlineShop, orderAt } from "../../world/parts/online_shop";
import { PGDG, postgres, postgresRole } from "../../world/parts/postgres";
import { fileServer } from "../../world/parts/programs";
import type { Role, Talk } from "../../world/contract";
import { plantRepo } from "../../world/git";
import type { Host } from "../../world/host";
import { stamp } from "../../world/host_clock";
import { hash } from "../../world/random";
import { plant, withMeta } from "../../world/spec";
import { open as openApp } from "../../world/systems/darwin";
import { DAY, GB, HOUR, MB, MINUTE, OPENED, ago, iso } from "../../world/time";
import { CI_LOST, office } from "./events";
import { BEN } from "./people";
import { SHOP } from "./online_shop";

/** The copy that nobody needs any more: 148 GB of the disk of files-01. */
export const OLD_BACKUP = "/srv/backup/old/share-before-migration-2025-03.tar.gz";

const YEAR = new Date(OPENED * 1000).getUTCFullYear();

const TALKS: Record<string, Talk[]> = {
    accounting: [
        { by: "BookkeepingServer", source: "Bookkeeping Server", every: 9 * MINUTE, say: ({ at }) => `Invoice R-${YEAR}-${4100 + Math.floor((at - OPENED) / (7 * MINUTE))} was booked by dora.` },
        { by: "BookkeepingServer", source: "Bookkeeping Server", every: 2 * HOUR, priority: 4, say: ({ pick }) => `The scan scan-${1200 + Math.floor(pick(4) * 90)}.tif has no invoice number and waits in C:\\Accounting\\Scans.` },
        { by: "MSSQL$BOOKS", source: "MSSQL$BOOKS", every: DAY, after: 21 * HOUR + 43 * MINUTE + 18, steady: true, say: () => "Database backed up. Database: Books, creation date(time): 2024/10/03(09:12:41), pages dumped: 807425, first LSN: 4127:18320:37, last LSN: 4127:18352:1, number of dump devices: 1." },
    ],
    files: [{ by: "smbd", every: 13 * MINUTE, say: ({ pick }) => `connect to service projects from 198.51.100.${70 + Math.floor(pick(7) * 25)}` }],
    mail: [
        { by: "postfix", file: "/var/log/maillog", every: 70, say: ({ at, pick, host }) => `${stamp(at)} ${host.facts.name} postfix/smtpd[${2000 + Math.floor(pick(7) * 7000)}]: connect from unknown[${customer(pick)}]` },
        { by: "dovecot", file: "/var/log/maillog", every: 95, say: ({ at, pick, host }) => `${stamp(at)} ${host.facts.name} dovecot[912]: imap-login: Login: user=<${pick(7) > 0.5 ? "ada" : "support"}>, method=PLAIN, rip=198.51.100.${77 + Math.floor(pick(8) * 15)}, TLS` },
    ],
    metrics: [{ by: "prometheus", every: 2 * HOUR, steady: true, say: ({ pick }) => `level=INFO source=head.go component=tsdb msg="Head GC completed" duration=${(90 + pick(7) * 160).toFixed(3)}ms` }],
    pickup: [{ by: "label-printer", every: 11 * MINUTE, say: ({ at, pick }) => `label for order ${orderAt(SHOP.order, at, pick)} printed` }],
};

function db(host: Host) {
    const link = host.facts.name === "db-01" ? { replica: "198.51.100.31" } : { primary: "192.0.2.31" };
    postgres(host, PGDG, { ...link, name: "shop", from: "192.0.2.21", clients: [40112, 40118, 40126, 51934, 51940, 51952, 53308, 53316], size: 141 * GB, dump: 9.31 });
}

function files(host: Host) {
    fileServer(host, [["198.51.100.34", 0.7], ["198.51.100.58", 3.4]]);
    const share = { projects: { "atlas": { "plans.zip": 41 * GB, "scans.tar": 63 * GB }, "harbor": { "models.zip": 58 * GB, "survey.csv": 1.4 * GB } }, media: { "training-videos.tar": 80 * GB }, archive: { "2023.tar.gz": 19 * GB, "2024.tar.gz": 22 * GB } };
    plant(host.files, "/srv/share", withMeta({ days: 6, owner: "ada" }, share));
    plantBackup(host, {
        days: 640, files: { [OLD_BACKUP.split("/").pop()!]: 148 * GB, "share-before-migration-2025-03.sha256": "5f1c0a3be27d94c86e0b7a41d2c9f3586b1e7d40a92c5f8837e6d1b04ca9e253  share-before-migration-2025-03.tar.gz\n" },
        text: "nightly/  written every night at 02:30 by backup.service. Keep the last 5.\nold/      copies from before the migration of March 2025.\n          Checked by ada, not needed since 2025-06-30. Can be deleted.\n",
    });
    host.note = "File server of the office. backup.service writes to /srv/backup/nightly every night; /srv/backup/README.txt says what is kept.";
}

function ci(host: Host) {
    host.add({ name: "ci-runner.service", description: "Runner for builds", program: { command: "/usr/local/bin/ci-runner", user: "deploy", cpu: 42, memory: 3.1 * GB, threads: 31 } });
    plant(host.files, "/home/deploy/builds", withMeta({ owner: "deploy", days: 1 }, { cache: { "modules.tar": 18 * GB }, "last.log": "build 4711: ok\n" }));
    for (const [i, name] of ["web", "orders", "stock", "worker"].entries()) {
        const built = CI_LOST - (0.7 + 9.3 * i + 7 * hash(host.seed, i, 93)) * HOUR;
        plantRepo(host, `/home/deploy/builds/${name}`, { owner: "deploy", at: Math.floor(built), fetched: Math.floor(built) - 9, remote: `https://git.example.com/shop/${name}.git`, ...(name === "web" && { branch: "release/2.14" }) });
    }
    plant(host.files, "/home/deploy/.nvm", withMeta({ owner: "deploy", days: 34 }, { alias: { default: "22\n" }, versions: { node: { "v22.12.0": { bin: { node: 118 * MB } }, "v20.18.1": { bin: { node: 95 * MB } } } } }));
}

function mail(host: Host) {
    host.add({ name: "postfix.service", description: "Postfix Mail Transport Agent", program: { command: "/usr/libexec/postfix/master -w", user: "root", cpu: 0.05, memory: 9 * MB, threads: 1, workers: [["qmgr -l -t unix -u", 0.2], ["pickup -l -t unix -u", 0.03], ["tlsmgr -l -t unix -u", 0.02], ["smtpd -n smtp -t inet -u", 1.1]].map(([command, cpu]) => ({ command: command as string, user: "postfix", cpu: cpu as number, memory: (9 + 6 * (cpu as number)) * MB, threads: 1 })) }, ports: [{ port: 25 }] });
    host.add({ name: "dovecot.service", description: "Dovecot IMAP/POP3 email server", program: { command: "/usr/sbin/dovecot -F", user: "root", cpu: 0.03, memory: 7 * MB, threads: 1, workers: [["anvil", "dovecot", 0.01, 4], ["log", "root", 0.02, 4], ["config", "root", 0.05, 9], ["stats", "dovecot", 0.04, 8], ["imap-login", "dovenull", 0.2, 11], ["imap", "ada", 0.9, 24]].map(([what, user, cpu, megabytes]) => ({ command: `dovecot/${what}`, user: user as string, cpu: cpu as number, memory: (megabytes as number) * MB, threads: 1 })) }, ports: [{ port: 993 }] });
    plant(host.files, "/var/log", withMeta({ days: 0 }, { maillog: "", "maillog-1": withMeta({ days: 1 }, 6.3 * MB) }));
    plant(host.files, "/var/mail", { ada: 1.2 * GB, support: 11.8 * GB });
}

function metrics(host: Host) {
    host.add({ name: "prometheus.service", description: "Monitoring system and time series database", program: { command: "/usr/bin/prometheus --storage.tsdb.retention.time=90d", user: "prometheus", cpu: 14, memory: 3.4 * GB, threads: 15 }, ports: [{ port: 9090 }] });
    plant(host.files, "/etc/prometheus", withMeta({ owner: "ada", days: 63 }, { "prometheus.yml": "global:\n  scrape_interval: 15s\n\nscrape_configs:\n  - job_name: node\n    static_configs:\n      - targets: [192.0.2.11:9100, 192.0.2.12:9100, 192.0.2.21:9100, 192.0.2.31:9100]\n  - job_name: haproxy\n    static_configs:\n      - targets: [203.0.113.14:8404]\n" }));
    plantRepo(host, "/etc/prometheus", { owner: "ada", at: ago(63 * DAY + 4 * HOUR) });
    plant(host.files, "/var/lib/prometheus", withMeta({ owner: "prometheus", days: 0 }, { chunks: { "000114": 38 * GB, "000115": 22 * GB }, wal: { "00000812": 1.1 * GB } }));
}

function pickup(host: Host) {
    host.add({ name: "cups.service", description: "CUPS Scheduler", program: { command: "/usr/sbin/cupsd -l", user: "root", cpu: 0.4, memory: 11 * MB, threads: 2 }, ports: [{ port: 631, local: true }] });
    host.add({ name: "label-printer.service", description: "Prints the labels of the pickup point", program: { command: "/usr/bin/python3 /opt/labels/print.py", user: "deploy", cpu: 2.3, memory: 58 * MB, threads: 3 } });
    plant(host.files, "/opt/labels", withMeta({ owner: "deploy", days: 47 }, { "print.py": "#!/usr/bin/env python3\n\"\"\"Asks the shop for new parcels and prints a label for each.\"\"\"\n\nimport json, subprocess, time, urllib.request\n\nURL = \"https://shop.example.com/api/pickup/sao-paulo\"\n\nwhile True:\n    for parcel in json.load(urllib.request.urlopen(URL)):\n        subprocess.run([\"lp\", \"-d\", \"labels\", parcel[\"label\"]], check=True)\n    time.sleep(20)\n" }));
    // ben put the token into the address, so that the pickup point can fetch by itself.
    plantRepo(host, "/opt/labels", { owner: "deploy", at: ago(47 * DAY + 3 * HOUR + 517), fetched: ago(5 * DAY + 2 * HOUR + 91), remote: "https://pickup:not-a-real-token@git.example.com/shop/labels.git" });
}

/** The programs of the accounting, on Windows. */
function accounting(host: Host) {
    const program = (command: string, user: string, cpu: number, megabytes: number) => ({ command, user, cpu, memory: megabytes * MB, threads: 31 });
    host.add({ name: "BookkeepingServer", description: "Bookkeeping Server", starts: "automatic", program: program('"C:\\Program Files\\Bookkeeping\\server.exe" --port 8443', "NETWORK SERVICE", 6, 412), ports: [{ port: 8443 }] });
    host.add({ name: "MSSQL$BOOKS", description: "SQL Server (BOOKS)", starts: "automatic", program: program('"C:\\Program Files\\Microsoft SQL Server\\MSSQL16.BOOKS\\MSSQL\\Binn\\sqlservr.exe" -sBOOKS', "NT Service\\MSSQL$BOOKS", 9, 3900), ports: [{ port: 1433, local: true }] });
    host.add({ name: "SQLAgent$BOOKS", description: "SQL Server Agent (BOOKS)", starts: "disabled", state: "inactive" });
    host.add({ name: "SQLWriter", description: "SQL Server VSS Writer", starts: "automatic", program: program('"C:\\Program Files\\Microsoft SQL Server\\90\\Shared\\sqlwriter.exe"', "SYSTEM", 0.05, 9) });
    const nights = [7, 6, 5, 4, 3, 2, 1].map((night): [number, number] => [night, office.at(night, "22:43:18") + 7 * night]);
    plant(host.files, "/C:", {
        Accounting: withMeta({ owner: "dora", days: 1 }, {
            Backup: Object.fromEntries(nights.map(([night, at]) => [`books-${iso(at).slice(0, 10)}.bak`, withMeta({ at }, (6.31 - night * 0.004) * GB)])),
            Invoices: { [`${YEAR - 1}.zip`]: withMeta({ days: 351 }, 2.7 * GB), [`${YEAR}.zip`]: withMeta({ days: 3 }, 3.4 * GB) }, Scans: { "inbox.tif": 214 * MB, "README.txt": "The scanner puts its files here over SMBv1. Move them to Invoices once they are booked.\r\n" },
        }),
        "Program Files": { Bookkeeping: { "server.exe": 61 * MB, "server.log": withMeta({ days: 0 }, `${stamp(host.facts.bootedAt + 41)} Bookkeeping Server 11.4.2 listens on 8443\r\n`), "settings.ini": "[server]\r\nport=8443\r\ndatabase=.\\BOOKS\r\nscans=C:\\Accounting\\Scans\r\n" }, "Microsoft SQL Server": { "MSSQL16.BOOKS": { MSSQL: { Binn: { "sqlservr.exe": 0.7 * MB }, DATA: withMeta({ days: 0 }, { "books.mdf": 9.8 * GB, "books_log.ldf": 2.1 * GB }) } } } },
        Users: { dora: withMeta({ owner: "dora", days: 1 }, { Desktop: {}, Documents: { "year-end.xlsx": 1.9 * MB }, Downloads: {} }) },
    });
    host.note = "Accounting. The old scanner on the 2nd floor still needs SMBv1 (EnableSMB1Protocol). A new one comes in January; then turn it off.";
}

/** Where the pictures of the products are made. */
function pictures(host: Host) {
    openApp(host, "GIMP", 1900, 14, "emil");
    openApp(host, "Safari", 640, 5, "emil");
    const shoots = [["frames", 61], ["saddles", 38], ["lamps", 9]] as const;
    plant(host.files, "/Users/emil", withMeta({ owner: "emil", days: 1 }, {
        Desktop: {}, Documents: { "picture-sizes.txt": "Shop: 1600 x 1200, WebP, quality 82\nPrint: 300 dpi, TIFF\n" }, Downloads: {}, Library: { Caches: { GIMP: { "swap.dat": 5.2 * GB } } },
        Pictures: Object.fromEntries(shoots.map(([name, days], i) => [name, withMeta({ days }, { raw: { [`${name}-001.dng`]: 47 * MB, [`${name}-002.dng`]: 49 * MB, [`${name}-rest.zip`]: (38 - i * 9) * GB }, shop: { [`${name}-front.webp`]: 0.31 * MB, [`${name}-side.webp`]: 0.28 * MB } })])),
    }));
    plant(host.files, "/Applications", { "GIMP.app": 1.1 * GB });
    host.note = "Product pictures of emil. The finished ones go to the share projects on files-01.";
}

export const ROLES: Record<string, Role> = {
    ...onlineShop(SHOP),
    db: { build: db, plugins: ["databases-linux"], ...postgresRole(PGDG, "shop", [107, 114]) },
    files: {
        talks: TALKS.files, build: files, hours: "office", nightly: { command: "tar --create --gzip --file=/srv/backup/nightly/share.tar.gz /srv/share", user: "root", failed: true }, accounts: [["_rpc", 110, 65534, "", "/run/rpcbind"], ["statd", 111, 65534, "", "/var/lib/nfs"]],
        looks: ["sudo smbstatus -b", "ls -l /srv/share/projects", "df -h /srv", "ls /srv/backup/nightly"],
    },
    mail: {
        talks: TALKS.mail, build: mail, hours: "office", open: true, certificate: { path: "/etc/pki/tls/certs/mail.pem", name: "mail.example.com", daysLeft: 43 },
        accounts: [["postfix", 89, 89, "", "/var/spool/postfix"], ["dovecot", 97, 97, "Dovecot IMAP server", "/usr/libexec/dovecot"], ["dovenull", 996, 994, "Dovecot - unauthorized user", "/usr/libexec/dovecot"]],
        looks: ["mailq", "sudo tail -n 60 /var/log/maillog", "sudo postqueue -p", "sudo doveadm who"],
    },
    metrics: { talks: TALKS.metrics, build: metrics, accounts: [["prometheus", 113, 119, "Prometheus daemon", "/var/lib/prometheus"]], looks: ["promtool check config /etc/prometheus/prometheus.yml", "du -sh /var/lib/prometheus", "sudo systemctl reload prometheus"] },
    ci: { build: ci, by: BEN, hours: "office", docker: true, looks: ["ls -lt builds", "sudo systemctl status ci-runner", "docker system df", "du -sh builds/cache"] },
    accounting: {
        talks: TALKS.accounting, build: accounting, hours: "office", looks: [], users: [{ name: "dora", fullName: "Dora" }], opened: [["Bookkeeping Server", 8443]], variables: { BOOKS_HOME: "C:\\Program Files\\Bookkeeping" },
        programs: [["Bookkeeping Server", "11.4.2", "msi"], ["Microsoft SQL Server 2022 (64-bit)", "16.0.4225.2", "Programs"], ["Microsoft ODBC Driver 18 for SQL Server", "18.5.1.1", "msi", "18.5.2.1"]],
        tasks: [{ name: "Bookkeeping backup", path: "\\", at: "22:40:00", execute: "C:\\Program Files\\Bookkeeping\\server.exe", arguments: "--backup C:\\Accounting\\Backup" }],
    },
    pictures: { talks: [], build: pictures, hours: "office", looks: [], users: [{ name: "emil", fullName: "Emil" }] },
    pickup: { talks: TALKS.pickup, build: pickup, by: BEN, hours: "office", looks: ["lpstat -p", "sudo systemctl restart cups", "vcgencmd measure_temp"] },
};

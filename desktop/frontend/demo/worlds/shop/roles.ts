// What each kind of host does: its services, containers and files.

import { NIGHTLY, failed, nightlyFile } from "../../world/backup";
import type { Role, Talk } from "../../world/contract";
import { plantRepo } from "../../world/git";
import type { Host } from "../../world/host";
import { hash } from "../../world/random";
import { BACKUP_TAKES } from "../../world/rhythm";
import { plant, withMeta } from "../../world/spec";
import { DAY, GB, HOUR, MB, MINUTE, OPENED, ago, iso, stamp } from "../../world/time";
import { CI_LOST, DEPLOYED, DEPLOYED_API, NEW_VERSION, NGINX_CHANGED, OLD_VERSION } from "./events";
import { BEN } from "./people";
import { shopConf } from "./visits";

/** The copy that nobody needs any more: 148 GB of the disk of files-01. */
export const OLD_BACKUP = "/srv/backup/old/share-before-migration-2025-03.tar.gz";

/** What the programs of the shop write. */
const client = (pick: (n: number) => number) => `203.0.113.${10 + Math.floor(pick(2) ** 3 * 60)}`;
const page = (pick: (n: number) => number) => PAGES[Math.floor(pick(3) * PAGES.length)]!;
const status = (pick: (n: number) => number) => (pick(1) > 0.97 ? 502 : pick(1) > 0.92 ? 404 : 200);
/** The number of an order: one more each minute or so. */
const order = (at: number, pick: (n: number) => number) => 48_213 + Math.floor((at - OPENED) / 71) - Math.floor(pick(5) * 3);
const ms = (pick: (n: number) => number, most: number) => Math.round(3 + most * pick(6) ** 4);

const TALKS: Record<string, Talk[]> = {
    web: [
        { by: "nginx", file: "/var/log/nginx/access.log", every: 5, say: ({ at, pick }) => `${client(pick)} - - [${iso(at).slice(0, 19)}Z] "GET ${page(pick)} HTTP/1.1" ${status(pick)} ${200 + Math.floor(pick(4) * 48000)}` },
        { by: "shop", every: 7, say: ({ at, pick }) => `${iso(at).slice(0, 19)}Z GET ${page(pick)} ${status(pick)} ${ms(pick, 420)}ms` },
    ],
    api: [
        { by: "orders", every: 40, say: ({ at, pick }) => `${iso(at).slice(0, 19)}Z order ${order(at, pick)} accepted, ${1 + Math.floor(pick(7) * 5)} items` },
        { by: "stock", every: 25, say: ({ at, pick }) => `${iso(at).slice(0, 19)}Z stock of part ${1000 + Math.floor(pick(7) * 8600)} is ${Math.floor(pick(8) * 240)}` },
        { by: "worker", every: 45, say: ({ at, pick }) => `${iso(at).slice(0, 19)}Z job ${["mail", "invoice", "stock-sync"][Math.floor(pick(7) * 3)]} done in ${ms(pick, 2600)}ms` },
    ],
    db: [
        { by: "postgresql", file: "/var/log/postgresql/postgresql-17-main.log", every: 5 * MINUTE, steady: true, say: ({ at, pick }) => `${iso(at).slice(0, 19).replace("T", " ")} UTC [871] LOG:  checkpoint complete: wrote ${900 + Math.floor(pick(7) * 5200)} buffers (${(0.2 + pick(8)).toFixed(1)}%); 0 WAL file(s) added, 0 removed, ${1 + Math.floor(pick(9) * 4)} recycled` },
    ],
    files: [{ by: "smbd", every: 13 * MINUTE, say: ({ pick }) => `connect to service projects from 198.51.100.${70 + Math.floor(pick(7) * 25)}` }],
    mail: [
        { by: "postfix", file: "/var/log/maillog", every: 70, say: ({ at, pick, host }) => `${stamp(at)} ${host.facts.name} postfix/smtpd[${2000 + Math.floor(pick(7) * 7000)}]: connect from unknown[${client(pick)}]` },
        { by: "dovecot", file: "/var/log/maillog", every: 95, say: ({ at, pick, host }) => `${stamp(at)} ${host.facts.name} dovecot[912]: imap-login: Login: user=<${pick(7) > 0.5 ? "ada" : "support"}>, method=PLAIN, rip=198.51.100.${77 + Math.floor(pick(8) * 15)}, TLS` },
    ],
    metrics: [{ by: "prometheus", every: 2 * HOUR, steady: true, say: ({ pick }) => `level=INFO source=head.go component=tsdb msg="Head GC completed" duration=${(90 + pick(7) * 160).toFixed(3)}ms` }],
    edge: [{ by: "haproxy", every: 20, say: ({ pick }) => `${client(pick)}:${30_000 + Math.floor(pick(7) * 30_000)} shop web/web-0${pick(8) > 0.5 ? 1 : 2} 0/0/1/${ms(pick, 300)}/${ms(pick, 320)} ${status(pick)} ${200 + Math.floor(pick(4) * 48000)} "GET ${page(pick)} HTTP/1.1"` }],
    pickup: [{ by: "label-printer", every: 11 * MINUTE, say: ({ at, pick }) => `label for order ${order(at, pick)} printed` }],
};

const PAGES = ["/", "/", "/products", "/products/42", "/cart", "/login", "/api/stock", "/assets/app.js"];

const CERTIFICATE = "-----BEGIN CERTIFICATE-----\nThe demo has no certificate here, only its dates.\n-----END CERTIFICATE-----\n";
const PRIVATE_KEY = "The demo has no key here.\n";

function web(host: Host) {
    host.add({ name: "nginx.service", description: "A high performance web server and a reverse proxy server", program: { command: "nginx: master process /usr/sbin/nginx", user: "root", cpu: 34, memory: 210 * MB, threads: 9 }, ports: [{ port: 80 }, { port: 443 }] });
    const isNew = host.facts.name === "web-01";
    // ben came to web-02 while it was starting again, and it kept what it had.
    const created = isNew ? DEPLOYED + 33 : DEPLOYED - 19 * DAY - 2117;
    const image = `registry.example.com/shop/web:${isNew ? NEW_VERSION : OLD_VERSION}`;
    const since = Math.max(created, host.facts.bootedAt + 21) + 4;
    host.run({ name: "shop", image, state: "running", created, since, program: { command: "node server.js --port 3000", user: "deploy", cpu: 88, memory: 1.9 * GB, threads: 22 }, port: { host: 3000, container: 3000 }, folder: "/srv/shop" });
    host.run({ name: "shop-migrate", image, state: "exited", created, since: created + 41, program: { command: "node migrate.js", user: "deploy", cpu: 0, memory: 0 }, folder: "/srv/shop" });
    plant(host.files, "/etc/nginx", { "nginx.conf": "worker_processes auto;\nevents { worker_connections 4096; }\nhttp { include /etc/nginx/conf.d/*.conf; }\n", "conf.d": { "shop.conf": isNew ? withMeta({ at: NGINX_CHANGED }, shopConf(true)) : shopConf(false) }, ssl: { "shop.pem": CERTIFICATE, "shop.key": withMeta({ mode: 0o600 }, PRIVATE_KEY) } });
    plant(host.files, "/srv/shop", withMeta({ owner: "deploy", at: created - 40 }, { "compose.yaml": `services:\n  web:\n    image: ${image}\n    container_name: shop\n    ports: ["127.0.0.1:3000:3000"]\n    env_file: .env\n`, ".env": withMeta({ mode: 0o600 }, "NODE_ENV=production\nAPI_URL=http://192.0.2.21:8080\nSESSION_SECRET=not-a-real-secret\n") }));
    plantRepo(host, "/srv/shop", { owner: "deploy", at: DEPLOYED - 141 * DAY + 5113, fetched: DEPLOYED - 141 * DAY + 5113, remote: "git@git.example.com:shop/deploy.git" });
    plant(host.files, "/var/www", { shop: { "index.html": "<!doctype html>\n<title>Shop</title>\n", assets: { "app.js": 0.8 * MB, "app.css": 96_000 } } });
    plant(host.files, "/var/log/nginx", withMeta({ days: 0, owner: "www-data", mode: 0o755 }, { "access.log": "", "error.log": "", "access.log.1": withMeta({ days: 1 }, 412 * MB) }));
    plant(host.files, "/var/lib/docker", { overlay2: { layers: 6.4 * GB }, volumes: {} });
}

/** With the password of the database in it, for everybody on the host to read. */
const DATABASE_URL = "postgres://shop:bolts-and-nuts-4411@192.0.2.31:5432/shop";
const composeOfApi = `services:\n${["orders", "stock", "worker"].map((s) => `  ${s}:\n    image: registry.example.com/shop/${s}:${NEW_VERSION}\n    environment:\n      DATABASE_URL: ${DATABASE_URL}\n`).join("")}`;

function api(host: Host) {
    const created = DEPLOYED_API + 27;
    const run = (name: string, cpu: number, memory: number, port?: number) =>
        host.run({ name, image: `registry.example.com/shop/${name}:${NEW_VERSION}`, state: "running", created, since: Math.max(created, host.facts.bootedAt) + 6 + Math.floor(3 * hash(host.seed, memory * 10)), program: { command: `/app/${name}${port ? ` --listen :${port}` : ""}`, user: "deploy", cpu, memory: memory * GB, threads: 18 }, port: port ? { host: port, container: port } : undefined, folder: "/srv/api" });
    run("orders", 64, 1.1, 8080);
    run("stock", 41, 0.8, 8081);
    run("worker", 72, 1.6);
    plant(host.files, "/srv/api", withMeta({ owner: "deploy", at: DEPLOYED_API + 23 }, { "compose.yaml": composeOfApi }));
    plantRepo(host, "/srv/api", { owner: "deploy", at: DEPLOYED_API - 88 * DAY + 2977, fetched: DEPLOYED_API - 26 * DAY - 1408, remote: "git@git.example.com:shop/deploy.git" });
    plant(host.files, "/var/lib/docker", { overlay2: { layers: 9.1 * GB }, volumes: { cache: { data: 1.2 * GB } } });
}

function db(host: Host) {
    host.add({ name: "postgresql.service", description: "PostgreSQL RDBMS", program: { command: "/usr/lib/postgresql/17/bin/postgres -D /var/lib/postgresql/17/main", user: "postgres", cpu: 122, memory: 9.8 * GB, threads: 1 }, ports: [{ port: 5432 }] });
    plant(host.files, "/var/lib/postgresql", withMeta({ owner: "postgres", days: 0, mode: 0o750 }, { "17": { main: { base: { shop: 141 * GB, postgres: 7.6 * MB }, pg_wal: { segments: 4.1 * GB }, PG_VERSION: "17\n" } }, backup: withMeta({ mode: 0o750 }, {}) }));
    plant(host.files, "/var/log/postgresql", withMeta({ owner: "postgres", days: 0 }, { "postgresql-17-main.log": "" }));
    // Three dumps are kept; the last one is of the night that is over.
    const last = Math.floor(ago(2.5 * HOUR + BACKUP_TAKES) / DAY) * DAY + 2.5 * HOUR + BACKUP_TAKES;
    for (const night of [2, 1, 0]) {
        const at = last - night * DAY - Math.floor(240 * hash(host.seed, night, 91));
        host.files.put(`/var/lib/postgresql/backup/shop-${iso(at).slice(0, 10)}.dump`, { kind: "file", size: Math.round((9.31 - night * 0.04 + 0.01 * hash(host.seed, night, 92)) * GB), mode: 0o640, owner: "postgres", mtime: at });
    }
    plant(host.files, "/etc/cron.d", { "backup-shop": "# Dumps the database of the shop, and keeps the last three.\n30 2 * * * postgres /usr/local/bin/backup-shop /var/lib/postgresql/backup\n" });
    plant(host.files, "/usr/local/bin", { "backup-shop": withMeta({ mode: 0o755 }, "#!/bin/sh\nset -e\npg_dump --format=custom --file=\"$1/shop-$(date -u +%F).dump\" shop\nls -1t \"$1\"/shop-*.dump | tail -n +4 | xargs -r rm --\n") });
    const { diskFailed } = host.facts.hardware ?? {};
    if (diskFailed) {
        host.log("kernel", "nvme nvme1: Device not ready; aborting reset, CSTS=0x1", 3, diskFailed - 4);
        host.log("kernel", "md/raid1:md0: Disk failure on nvme1n1p2, disabling device.", 2, diskFailed);
        host.log("kernel", "md/raid1:md0: Operation continuing on 1 devices.", 2, diskFailed);
    }
}

function files(host: Host) {
    host.add({ name: "smbd.service", description: "Samba SMB Daemon", program: { command: "/usr/sbin/smbd --foreground --no-process-group", user: "root", cpu: 12, memory: 164 * MB, threads: 4 }, ports: [{ port: 445 }] });
    host.add({ name: "nfs-server.service", description: "NFS server and services", program: { command: "/usr/sbin/rpc.nfsd 8", user: "root", cpu: 9, memory: 22 * MB, threads: 8 }, ports: [{ port: 2049 }] });
    host.add({ name: "backup.service", description: "Nightly backup of /srv/share", state: "inactive", job: "backup" });

    const share = { projects: { "atlas": { "plans.zip": 41 * GB, "scans.tar": 63 * GB }, "harbor": { "models.zip": 58 * GB, "survey.csv": 1.4 * GB } }, media: { "training-videos.tar": 80 * GB }, archive: { "2023.tar.gz": 19 * GB, "2024.tar.gz": 22 * GB } };
    plant(host.files, "/srv/share", withMeta({ days: 6, owner: "ada" }, share));
    plant(host.files, "/srv/backup", {
        "README.txt": "nightly/  written every night at 02:30 by backup.service. Keep the last 5.\nold/      copies from before the migration of March 2025.\n          Checked by ada, not needed since 2025-06-30. Can be deleted.\n",
        nightly: {},
        old: withMeta({ days: 640 }, { [OLD_BACKUP.split("/").pop()!]: 148 * GB, "share-before-migration-2025-03.sha256": "5f1c0a3be27d94c86e0b7a41d2c9f3586b1e7d40a92c5f8837e6d1b04ca9e253  share-before-migration-2025-03.tar.gz\n" }),
    });
    // The last night but so many: the job starts at 02:30.
    const night = (before: number) => (Math.floor(ago(2.5 * HOUR) / DAY) - before) * DAY + 2.5 * HOUR;
    for (const days of [5, 4, 3, 2, 1]) {
        host.files.put(`${NIGHTLY}/${nightlyFile(night(days))}`, { kind: "file", size: Math.round(11.6 * GB), mode: 0o600, owner: "root", mtime: night(days) + 1900 });
    }
    host.files.dir(NIGHTLY).mtime = night(1);
    plant(host.files, "/etc/systemd/system", { "backup.service": "[Unit]\nDescription=Nightly backup of /srv/share\n\n[Service]\nType=oneshot\nExecStart=/usr/local/bin/backup /srv/share /srv/backup/nightly\n", "backup.timer": "[Timer]\nOnCalendar=02:30\nPersistent=true\n\n[Install]\nWantedBy=timers.target\n" });
    failed(host, host.service("backup")!, "No space left on device", night(0));
    host.note = "File server of the office. backup.service writes to /srv/backup/nightly every night; /srv/backup/README.txt says what is kept.";
}

function ci(host: Host) {
    host.add({ name: "ci-runner.service", description: "Runner for builds", program: { command: "/usr/local/bin/ci-runner", user: "deploy", cpu: 140, memory: 3.1 * GB, threads: 31 } });
    plant(host.files, "/home/deploy/builds", withMeta({ owner: "deploy", days: 1 }, { cache: { "modules.tar": 18 * GB }, "last.log": "build 4711: ok\n" }));
    for (const [i, name] of ["web", "orders", "stock", "worker"].entries()) {
        const built = CI_LOST - (0.7 + 9.3 * i + 7 * hash(host.seed, i, 93)) * HOUR;
        plantRepo(host, `/home/deploy/builds/${name}`, { owner: "deploy", at: Math.floor(built), fetched: Math.floor(built) - 9, remote: `https://git.example.com/shop/${name}.git`, ...(name === "web" && { branch: "release/2.14" }) });
    }
    plant(host.files, "/home/deploy/.nvm", withMeta({ owner: "deploy", days: 34 }, { alias: { default: "22\n" }, versions: { node: { "v22.12.0": { bin: { node: 118 * MB } }, "v20.18.1": { bin: { node: 95 * MB } } } } }));
}

function mail(host: Host) {
    host.add({ name: "postfix.service", description: "Postfix Mail Transport Agent", program: { command: "/usr/libexec/postfix/master -w", user: "root", cpu: 3, memory: 48 * MB, threads: 1 }, ports: [{ port: 25 }] });
    host.add({ name: "dovecot.service", description: "Dovecot IMAP/POP3 email server", program: { command: "/usr/sbin/dovecot -F", user: "root", cpu: 5, memory: 92 * MB, threads: 6 }, ports: [{ port: 993 }] });
    plant(host.files, "/var/log", withMeta({ days: 0 }, { maillog: "", "maillog-1": withMeta({ days: 1 }, 6.3 * MB) }));
    plant(host.files, "/var/mail", { ada: 1.2 * GB, support: 11.8 * GB });
}

function metrics(host: Host) {
    host.add({ name: "prometheus.service", description: "Monitoring system and time series database", program: { command: "/usr/bin/prometheus --storage.tsdb.retention.time=90d", user: "prometheus", cpu: 48, memory: 3.4 * GB, threads: 15 }, ports: [{ port: 9090 }] });
    plant(host.files, "/etc/prometheus", withMeta({ owner: "ada", days: 63 }, { "prometheus.yml": "global:\n  scrape_interval: 15s\n\nscrape_configs:\n  - job_name: node\n    static_configs:\n      - targets: [192.0.2.11:9100, 192.0.2.12:9100, 192.0.2.21:9100, 192.0.2.31:9100]\n  - job_name: haproxy\n    static_configs:\n      - targets: [203.0.113.14:8404]\n" }));
    plantRepo(host, "/etc/prometheus", { owner: "ada", at: ago(63 * DAY + 4 * HOUR) });
    plant(host.files, "/var/lib/prometheus", withMeta({ owner: "prometheus", days: 0 }, { chunks: { "000114": 38 * GB, "000115": 22 * GB }, wal: { "00000812": 1.1 * GB } }));
}

function edge(host: Host) {
    host.add({ name: "haproxy.service", description: "HAProxy Load Balancer", program: { command: "/usr/sbin/haproxy -Ws -f /etc/haproxy/haproxy.cfg", user: "haproxy", cpu: 26, memory: 140 * MB, threads: 5 }, ports: [{ port: 80 }, { port: 443 }] });
    plant(host.files, "/etc/haproxy", { certs: { "shop.pem": withMeta({ mode: 0o600, days: 78 }, CERTIFICATE) }, "haproxy.cfg": "frontend shop\n    bind :443\n    default_backend web\nbackend web\n    server web-01 192.0.2.11:443 check\n    server web-02 192.0.2.12:443 check\n" });
}

function pickup(host: Host) {
    host.add({ name: "cups.service", description: "CUPS Scheduler", program: { command: "/usr/sbin/cupsd -l", user: "root", cpu: 0.4, memory: 11 * MB, threads: 2 }, ports: [{ port: 631, local: true }] });
    host.add({ name: "label-printer.service", description: "Prints the labels of the pickup point", program: { command: "/usr/bin/python3 /opt/labels/print.py", user: "deploy", cpu: 2.3, memory: 58 * MB, threads: 3 } });
    plant(host.files, "/opt/labels", withMeta({ owner: "deploy", days: 47 }, { "print.py": "#!/usr/bin/env python3\n\"\"\"Asks the shop for new parcels and prints a label for each.\"\"\"\n\nimport json, subprocess, time, urllib.request\n\nURL = \"https://shop.example.com/api/pickup/sao-paulo\"\n\nwhile True:\n    for parcel in json.load(urllib.request.urlopen(URL)):\n        subprocess.run([\"lp\", \"-d\", \"labels\", parcel[\"label\"]], check=True)\n    time.sleep(20)\n" }));
    // ben put the token into the address, so that the pickup point can fetch by itself.
    plantRepo(host, "/opt/labels", { owner: "deploy", at: ago(47 * DAY + 3 * HOUR + 517), fetched: ago(5 * DAY + 2 * HOUR + 91), remote: "https://pickup:not-a-real-token@git.example.com/shop/labels.git" });
}

const versionOf = (h: Host, container: string) => h.containers.find((c) => c.name === container)!.image.split(":").pop()!;

export const ROLES: Record<string, Role> = {
    web: {
        talks: TALKS.web, build: web, by: BEN, docker: true, open: true, certificate: { path: "/etc/nginx/ssl/shop.pem", name: "shop.example.com", daysLeft: 61 },
        looks: ["docker ps", "docker logs --tail 50 shop", "sudo nginx -t", "tail -n 40 /var/log/nginx/error.log", "curl -sI http://127.0.0.1:3000/", "sudo systemctl reload nginx"],
        answers: { 3000: { "/version": (h) => `{"version":"${versionOf(h, "shop")}"}\n`, "/": () => "<!doctype html><title>Bicycle parts</title>\n" } },
    },
    api: {
        talks: TALKS.api, build: api, by: BEN, docker: true, answers: { 8080: { "/health": () => '{"status":"ok"}\n' } },
        looks: ["docker ps", "docker logs --since 10m orders", "docker logs --tail 100 worker", "docker stats --no-stream", "cat /srv/api/compose.yaml", "curl -s http://127.0.0.1:8080/health"],
    },
    db: {
        talks: TALKS.db, build: db, nightly: { command: "pg_dump --format=custom shop", user: "postgres" }, accounts: [["postgres", 107, 114, "PostgreSQL administrator", "/var/lib/postgresql", "/bin/bash"]],
        looks: ["sudo -u postgres psql -c 'select count(*) from pg_stat_activity'", "sudo -u postgres psql -l", "df -h /var/lib/postgresql", "sudo tail -n 50 /var/log/postgresql/postgresql-17-main.log"],
    },
    files: {
        talks: TALKS.files, build: files, office: true, nightly: { command: "tar --create --gzip --file=/srv/backup/nightly/share.tar.gz /srv/share", user: "root", failed: true }, accounts: [["_rpc", 110, 65534, "", "/run/rpcbind"], ["statd", 111, 65534, "", "/var/lib/nfs"]],
        looks: ["sudo smbstatus -b", "ls -l /srv/share/projects", "df -h /srv", "ls /srv/backup/nightly"],
    },
    mail: {
        talks: TALKS.mail, build: mail, office: true, open: true, certificate: { path: "/etc/pki/tls/certs/mail.pem", name: "mail.example.com", daysLeft: 43 },
        accounts: [["postfix", 89, 89, "", "/var/spool/postfix"], ["dovecot", 97, 97, "Dovecot IMAP server", "/usr/libexec/dovecot"], ["dovenull", 996, 994, "Dovecot - unauthorized user", "/usr/libexec/dovecot"]],
        looks: ["mailq", "sudo tail -n 60 /var/log/maillog", "sudo postqueue -p", "sudo doveadm who"],
    },
    metrics: { talks: TALKS.metrics, build: metrics, accounts: [["prometheus", 113, 119, "Prometheus daemon", "/var/lib/prometheus"]], looks: ["promtool check config /etc/prometheus/prometheus.yml", "du -sh /var/lib/prometheus", "sudo systemctl reload prometheus"] },
    ci: { build: ci, by: BEN, office: true, docker: true, looks: ["ls -lt builds", "sudo systemctl status ci-runner", "docker system df", "du -sh builds/cache"] },
    // Its certificate was not renewed.
    edge: {
        talks: TALKS.edge, build: edge, open: true, accounts: [["haproxy", 112, 118, "", "/var/lib/haproxy"]], certificate: { path: "/etc/haproxy/certs/shop.pem", name: "shop.example.com", daysLeft: 12 },
        looks: ["sudo haproxy -c -f /etc/haproxy/haproxy.cfg", "echo 'show stat' | sudo socat stdio /run/haproxy/admin.sock", "sudo systemctl reload haproxy"],
    },
    pickup: { talks: TALKS.pickup, build: pickup, by: BEN, office: true, looks: ["lpstat -p", "sudo systemctl restart cups", "vcgencmd measure_temp"] },
};

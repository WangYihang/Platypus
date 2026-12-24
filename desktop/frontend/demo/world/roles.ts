// What each kind of host does: its services, containers and files.

import { NIGHTLY, failed, nightlyFile } from "./backup";
import { newDir } from "./files";
import type { Host } from "./host";
import { hash } from "./random";
import { plant, withMeta } from "./spec";
import { DEPLOYED, DEPLOYED_API, NEW_VERSION, NGINX_CHANGED, OLD_VERSION, shopConf } from "./story";
import { DAY, GB, HOUR, MB, ago, iso } from "./time";

/** The copy that nobody needs any more: 148 GB of the disk of files-01. */
export const OLD_BACKUP = "/srv/backup/old/share-before-migration-2025-03.tar.gz";

const PAGES = ["/", "/", "/products", "/products/42", "/cart", "/login", "/api/stock", "/assets/app.js"];

const CERTIFICATE = "-----BEGIN CERTIFICATE-----\nThe demo has no certificate here, only its dates.\n-----END CERTIFICATE-----\n";
const PRIVATE_KEY = "The demo has no key here.\n";

/** Lines of a web server, made up but always the same. */
function accessLog(host: Host, count: number): string {
    const line = (i: number) => {
        const pick = (n: number) => hash(host.seed, i, n);
        const status = pick(1) > 0.97 ? 502 : pick(1) > 0.92 ? 404 : 200;
        const time = iso(ago((count - i) * 9)).slice(0, 19);
        return `203.0.113.${10 + Math.floor(pick(2) ** 3 * 60)} - - [${time}Z] "GET ${PAGES[Math.floor(pick(3) * PAGES.length)]} HTTP/1.1" ${status} ${200 + Math.floor(pick(4) * 48000)}`;
    };
    return `${Array.from({ length: count }, (_, i) => line(i)).join("\n")}\n`;
}

function web(host: Host) {
    host.add({ name: "nginx.service", description: "A high performance web server and a reverse proxy server", program: { command: "nginx: master process /usr/sbin/nginx", user: "root", cpu: 34, memory: 210 * MB, threads: 9 }, ports: [{ port: 80 }, { port: 443 }] });
    const isNew = host.facts.name === "web-01";
    // ben came to web-02 while it was starting again, and it kept what it had.
    const created = isNew ? DEPLOYED + 33 : DEPLOYED - 19 * DAY - 2117;
    const image = `registry.example.com/shop/web:${isNew ? NEW_VERSION : OLD_VERSION}`;
    const since = Math.max(created, host.facts.bootedAt + 21) + 4;
    host.run({ name: "shop", image, state: "running", created, since, program: { command: "node server.js --port 3000", user: "deploy", cpu: 88, memory: 1.9 * GB, threads: 22 }, port: { host: 3000, container: 3000 } });
    host.run({ name: "shop-migrate", image, state: "exited", created, since: created + 41, program: { command: "node migrate.js", user: "deploy", cpu: 0, memory: 0 } });
    plant(host.files, "/etc/nginx", { "nginx.conf": "worker_processes auto;\nevents { worker_connections 4096; }\nhttp { include /etc/nginx/conf.d/*.conf; }\n", "conf.d": { "shop.conf": isNew ? withMeta({ at: NGINX_CHANGED }, shopConf(true)) : shopConf(false) }, ssl: { "shop.pem": CERTIFICATE, "shop.key": withMeta({ mode: 0o600 }, PRIVATE_KEY) } });
    plant(host.files, "/srv/shop", withMeta({ owner: "deploy", at: created - 40 }, { "compose.yaml": `services:\n  web:\n    image: ${image}\n    container_name: shop\n    ports: ["127.0.0.1:3000:3000"]\n    env_file: .env\n`, ".env": withMeta({ mode: 0o600 }, "NODE_ENV=production\nAPI_URL=http://192.0.2.21:8080\nSESSION_SECRET=not-a-real-secret\n") }));
    plant(host.files, "/var/www", { shop: { "index.html": "<!doctype html>\n<title>Shop</title>\n", assets: { "app.js": 0.8 * MB, "app.css": 96_000 } } });
    plant(host.files, "/var/log/nginx", withMeta({ days: 0, owner: "www-data", mode: 0o755 }, { "access.log": accessLog(host, 400), "error.log": "", "access.log.1": withMeta({ days: 1 }, 412 * MB) }));
    plant(host.files, "/var/lib/docker", { overlay2: { layers: 6.4 * GB }, volumes: {} });
}

/** With the password of the database in it, for everybody on the host to read. */
export const DATABASE_URL = "postgres://shop:bolts-and-nuts-4411@192.0.2.31:5432/shop";
const composeOfApi = `services:\n${["orders", "stock", "worker"].map((s) => `  ${s}:\n    image: registry.example.com/shop/${s}:${NEW_VERSION}\n    environment:\n      DATABASE_URL: ${DATABASE_URL}\n`).join("")}`;

function api(host: Host) {
    const created = DEPLOYED_API + 27;
    const run = (name: string, cpu: number, memory: number, port?: number) =>
        host.run({ name, image: `registry.example.com/shop/${name}:${NEW_VERSION}`, state: "running", created, since: Math.max(created, host.facts.bootedAt) + 6 + Math.floor(3 * hash(host.seed, memory * 10)), program: { command: `/app/${name}${port ? ` --listen :${port}` : ""}`, user: "deploy", cpu, memory: memory * GB, threads: 18 }, port: port ? { host: port, container: port } : undefined });
    run("orders", 64, 1.1, 8080);
    run("stock", 41, 0.8, 8081);
    run("worker", 72, 1.6);
    plant(host.files, "/srv/api", withMeta({ owner: "deploy", at: DEPLOYED_API + 23 }, { "compose.yaml": composeOfApi }));
    plant(host.files, "/var/lib/docker", { overlay2: { layers: 9.1 * GB }, volumes: { cache: { data: 1.2 * GB } } });
}

function db(host: Host) {
    host.add({ name: "postgresql.service", description: "PostgreSQL RDBMS", program: { command: "/usr/lib/postgresql/17/bin/postgres -D /var/lib/postgresql/17/main", user: "postgres", cpu: 122, memory: 9.8 * GB, threads: 1 }, ports: [{ port: 5432 }] });
    plant(host.files, "/var/lib/postgresql", withMeta({ owner: "postgres", days: 0, mode: 0o750 }, { "17": { main: { base: { shop: 141 * GB, postgres: 7.6 * MB }, pg_wal: { segments: 4.1 * GB }, PG_VERSION: "17\n" } } }));
}

function cache(host: Host) {
    host.add({ name: "valkey-server.service", description: "Advanced key-value store", program: { command: "/usr/bin/valkey-server 0.0.0.0:6379", user: "valkey", cpu: 21, memory: 5.7 * GB, threads: 5 }, ports: [{ port: 6379 }] });
    plant(host.files, "/var/lib/valkey", withMeta({ owner: "valkey", days: 0 }, { "dump.rdb": 2.9 * GB }));
}

function queue(host: Host) {
    host.add({ name: "nats-server.service", description: "NATS messaging server", program: { command: "/usr/bin/nats-server -c /etc/nats/nats.conf", user: "nats", cpu: 37, memory: 0.6 * GB, threads: 12 }, ports: [{ port: 4222 }, { port: 8222, local: true }] });
    plant(host.files, "/etc/nats", { "nats.conf": "port: 4222\nhttp: 127.0.0.1:8222\njetstream { store_dir: /var/lib/nats }\n" });
    plant(host.files, "/var/lib/nats", withMeta({ owner: "nats", days: 0 }, { jetstream: { orders: 7.4 * GB, mail: 0.3 * GB } }));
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
}

function mail(host: Host) {
    host.add({ name: "postfix.service", description: "Postfix Mail Transport Agent", program: { command: "/usr/libexec/postfix/master -w", user: "root", cpu: 3, memory: 48 * MB, threads: 1 }, ports: [{ port: 25 }] });
    host.add({ name: "dovecot.service", description: "Dovecot IMAP/POP3 email server", program: { command: "/usr/sbin/dovecot -F", user: "root", cpu: 5, memory: 92 * MB, threads: 6 }, ports: [{ port: 993 }] });
    plant(host.files, "/var/log", withMeta({ days: 0 }, { maillog: 6.3 * MB }));
    plant(host.files, "/var/mail", { ada: 1.2 * GB, support: 11.8 * GB });
}

function metrics(host: Host) {
    host.add({ name: "prometheus.service", description: "Monitoring system and time series database", program: { command: "/usr/bin/prometheus --storage.tsdb.retention.time=90d", user: "prometheus", cpu: 48, memory: 3.4 * GB, threads: 15 }, ports: [{ port: 9090 }] });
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
}

export const ROLES: Record<string, (host: Host) => void> = { web, api, db, cache, queue, files, ci, mail, metrics, edge, pickup };

/** The mount points have to be there before something is put into them. */
export const mountPoint = (host: Host, path: string) => host.files.find(path) ?? host.files.put(path, newDir(host.facts.bootedAt));

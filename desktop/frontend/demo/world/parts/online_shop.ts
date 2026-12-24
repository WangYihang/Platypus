// An online shop: a proxy, web servers and services in containers, and the release that only
// one of the web servers got. A world says what it is called, where it is and who runs it.

import type { Role } from "../contract";
import { plantRepo } from "../git";
import type { Host } from "../host";
import { isoLocal } from "../host_clock";
import type { Person } from "../people";
import { hash } from "../random";
import { plant, withMeta } from "../spec";
import { DAY, GB, MB, OPENED } from "../time";
import { type Visit, visit } from "../visits";
import { deploy } from "./deploy";
import { NGINX_LOGGED, haproxy, nginx, webUser } from "./programs";

export interface OnlineShop {
    /** Of the container, its folder and its images. */
    name: string;
    title: string;
    domain: string;
    by: Person;
    /** The two versions, and when web-01 and api-01 got the new one while web-02 started again. */
    from: string;
    to: string;
    deployed: number;
    deployedApi: number;
    /** When the nginx of web-01 was changed: it lets larger files through. */
    nginxChanged: number;
    /** What the visits are called, and the line above the setting. */
    texts: { deploy: (host: string) => string; nginx: string; comment?: string };
    api: string;
    database: string;
    web: [host: string, ip: string][];
    /** The number of the order that comes as the page opens. */
    order: number;
}

type Pick = (n: number) => number;
const PAGES = ["/", "/", "/products", "/products/42", "/cart", "/login", "/api/stock", "/assets/app.js"];
/** Somebody on the internet: a few come often. */
export const customer = (pick: Pick) => `203.0.113.${10 + Math.floor(pick(2) ** 3 * 60)}`;
const page = (pick: Pick) => PAGES[Math.floor(pick(3) * PAGES.length)]!;
const status = (pick: Pick) => (pick(1) > 0.97 ? 502 : pick(1) > 0.92 ? 404 : 200);
const ms = (pick: Pick, most: number) => Math.round(3 + most * pick(6) ** 4);
/** The number of an order: one more each minute or so. */
export const orderAt = (first: number, at: number, pick: Pick) => first + Math.floor((at - OPENED) / 71) - Math.floor(pick(5) * 3);

export const CERTIFICATE = "-----BEGIN CERTIFICATE-----\nThe demo has no certificate here, only its dates.\n-----END CERTIFICATE-----\n";
const PRIVATE_KEY = "The demo has no key here.\n";
const SERVICES = ["orders", "stock", "worker"];
const registryOf = ({ name }: OnlineShop) => `registry.example.com/${name}`;

const LIMIT = { before: "    client_max_body_size 8m;", after: "    client_max_body_size 20m;" };
export const nginxConf = ({ name, domain, texts }: OnlineShop, changed: boolean) =>
    `server {\n    listen 443 ssl;\n    server_name ${domain};\n    ssl_certificate /etc/nginx/ssl/${name}.pem;\n    ssl_certificate_key /etc/nginx/ssl/${name}.key;\n${texts.comment ? `    # ${texts.comment}\n` : ""}${changed ? LIMIT.after : LIMIT.before}\n    location / {\n        proxy_pass http://127.0.0.1:3000;\n        proxy_set_header Host $host;\n    }\n}\n`;

/** What the container says that prepares the database for a release. */
const MIGRATED: [after: number, message: string][] = [[37, "connected to the database"], [38, "schema is at 118, 2 migrations to run"], [39, "119 add_delivery_note ... ok"], [41, "120 index_orders_by_customer ... ok"], [41, "done"]];

function web(shop: OnlineShop, host: Host) {
    const { name, title, by, from, to, deployed } = shop;
    const [folder, config, owner] = [`/srv/${name}`, `${name}.conf`, by.account];
    nginx(host, 0.9);
    const isNew = host.facts.name === shop.web[0]![0];
    // The release came to the other one while it was starting again, and it kept what it had.
    const created = isNew ? deployed + 33 : deployed - 19 * DAY - 2117;
    const image = `${registryOf(shop)}/web:${isNew ? to : from}`;
    const since = Math.max(created, host.facts.bootedAt + 21) + 4;
    host.run({ name, image, state: "running", created, since, program: { command: "node server.js --port 3000", user: owner, cpu: 31, memory: 1.9 * GB, threads: 22 }, port: { host: 3000, container: 3000 }, folder, says: { start: `${name} web listens on :3000`, stop: "SIGTERM: closing 4 connections, bye" } });
    host.run({ name: `${name}-migrate`, image, state: "exited", created, since: created + 41, program: { command: "node migrate.js", user: owner, cpu: 0, memory: 0 }, folder, log: MIGRATED.map(([after, message]) => ({ at: created + after, unit: "", message, priority: 6 })) });
    plant(host.files, "/etc/nginx", { "nginx.conf": NGINX_LOGGED, "conf.d": { [config]: isNew ? withMeta({ at: shop.nginxChanged }, nginxConf(shop, true)) : nginxConf(shop, false) }, ssl: { [`${name}.pem`]: CERTIFICATE, [`${name}.key`]: withMeta({ mode: 0o600 }, PRIVATE_KEY) } });
    plant(host.files, folder, withMeta({ owner, at: created - 40 }, { "compose.yaml": `services:\n  web:\n    image: ${image}\n    container_name: ${name}\n    ports: ["127.0.0.1:3000:3000"]\n    env_file: .env\n`, ".env": withMeta({ mode: 0o600 }, `NODE_ENV=production\nAPI_URL=http://${shop.api}:8080\nSESSION_SECRET=not-a-real-secret\n`) }));
    plantRepo(host, folder, { owner, at: deployed - 141 * DAY + 5113, fetched: deployed - 141 * DAY + 5113, remote: `git@git.example.com:${name}/deploy.git` });
    plant(host.files, "/var/www", { [name]: { "index.html": `<!doctype html>\n<title>${title}</title>\n`, assets: { "app.js": 0.8 * MB, "app.css": 96_000 } } });
    plant(host.files, "/var/log/nginx", withMeta({ days: 0, owner: webUser(host), mode: 0o755 }, { "access.log": "", "error.log": "", "access.log.1": withMeta({ days: 1 }, 412 * MB) }));
    plant(host.files, "/var/lib/docker", { overlay2: { layers: 6.4 * GB }, volumes: {} });
}

/** The password of the database is in the compose file, for everybody on the host to read. */
function api(shop: OnlineShop, host: Host) {
    const { by: { account: owner }, name: project, to, deployedApi } = shop;
    const created = deployedApi + 27;
    const image = (name: string) => `${registryOf(shop)}/${name}:${to}`;
    const run = (name: string, cpu: number, memory: number, port?: number) =>
        host.run({ name, image: image(name), state: "running", created, since: Math.max(created, host.facts.bootedAt) + 6 + Math.floor(3 * hash(host.seed, memory * 10)), program: { command: `/app/${name}${port ? ` --listen :${port}` : ""}`, user: owner, cpu, memory: memory * GB, threads: 18 }, port: port ? { host: port, container: port } : undefined, folder: "/srv/api", says: { start: `${name} ${to} started${port ? `, listens on :${port}` : ""}`, stop: "SIGTERM: shutting down" } });
    run("orders", 24, 1.1, 8080);
    run("stock", 13, 0.8, 8081);
    run("worker", 28, 1.6);
    plant(host.files, "/srv/api", withMeta({ owner, at: deployedApi + 23 }, { "compose.yaml": `services:\n${SERVICES.map((s) => `  ${s}:\n    image: ${image(s)}\n    environment:\n      DATABASE_URL: ${shop.database}\n`).join("")}` }));
    plantRepo(host, "/srv/api", { owner, at: deployedApi - 88 * DAY + 2977, fetched: deployedApi - 26 * DAY - 1408, remote: `git@git.example.com:${project}/deploy.git` });
    plant(host.files, "/var/lib/docker", { overlay2: { layers: 9.1 * GB }, volumes: { cache: { data: 1.2 * GB } } });
}

function edge({ name, web: servers }: OnlineShop, host: Host) {
    haproxy(host, "/etc/haproxy/haproxy.cfg");
    plant(host.files, "/etc/haproxy", { certs: { [`${name}.pem`]: withMeta({ mode: 0o600, days: 78 }, CERTIFICATE) }, "haproxy.cfg": `frontend ${name}\n    bind :443\n    default_backend web\nbackend web\n${servers.map(([server, ip]) => `    server ${server} ${ip}:443 check\n`).join("")}` });
}

/** A container that runs, and the version of its image. */
const versionOf = (h: Host, container: string) => h.containers.find((c) => c.name === container)!.image.split(":").pop()!;

export function onlineShop(shop: OnlineShop): Record<"web" | "api" | "edge", Role> {
    const { name, title, domain, by, order } = shop;
    return {
        web: {
            build: (h) => web(shop, h), by, plugins: ["web-servers-linux"], docker: true, open: true, certificate: { path: `/etc/nginx/ssl/${name}.pem`, name: domain, daysLeft: 61 },
            looks: ["docker ps", `docker logs --tail 50 ${name}`, "sudo nginx -t", "tail -n 40 /var/log/nginx/error.log", "curl -sI http://127.0.0.1:3000/", "sudo systemctl reload nginx"],
            answers: { 3000: { "/version": (h) => `{"version":"${versionOf(h, name)}"}\n`, "/": () => `<!doctype html><title>${title}</title>\n` } },
            talks: [
                { by: "nginx", file: "/var/log/nginx/access.log", every: 5, say: ({ at, pick }) => `${customer(pick)} - - [${isoLocal(at)}] "GET ${page(pick)} HTTP/1.1" ${status(pick)} ${200 + Math.floor(pick(4) * 48000)}` },
                { by: name, every: 7, say: ({ at, pick }) => `${isoLocal(at)} GET ${page(pick)} ${status(pick)} ${ms(pick, 420)}ms` },
            ],
        },
        api: {
            build: (h) => api(shop, h), by, docker: true, answers: { 8080: { "/health": () => '{"status":"ok"}\n' } },
            looks: ["docker ps", "docker logs --since 10m orders", "docker logs --tail 100 worker", "docker stats --no-stream", "cat /srv/api/compose.yaml", "curl -s http://127.0.0.1:8080/health"],
            talks: [
                { by: "orders", every: 40, say: ({ at, pick }) => `${isoLocal(at)} order ${orderAt(order, at, pick)} accepted, ${1 + Math.floor(pick(7) * 5)} items` },
                { by: "stock", every: 25, say: ({ at, pick }) => `${isoLocal(at)} stock of part ${1000 + Math.floor(pick(7) * 8600)} is ${Math.floor(pick(8) * 240)}` },
                { by: "worker", every: 45, say: ({ at, pick }) => `${isoLocal(at)} job ${["mail", "invoice", "stock-sync"][Math.floor(pick(7) * 3)]} done in ${ms(pick, 2600)}ms` },
            ],
        },
        // Its certificate was not renewed.
        edge: {
            build: (h) => edge(shop, h), open: true, accounts: [["haproxy", 112, 118, "", "/var/lib/haproxy"]], certificate: { path: `/etc/haproxy/certs/${name}.pem`, name: domain, daysLeft: 12 },
            looks: ["sudo haproxy -c -f /etc/haproxy/haproxy.cfg", "echo 'show stat' | sudo socat stdio /run/haproxy/admin.sock", "sudo systemctl reload haproxy"],
            talks: [{ by: "haproxy", every: 20, say: ({ pick }) => `${customer(pick)}:${30_000 + Math.floor(pick(7) * 30_000)} ${name} web/${shop.web[pick(8) > 0.5 ? 0 : 1]![0]} 0/0/1/${ms(pick, 300)}/${ms(pick, 320)} ${status(pick)} ${200 + Math.floor(pick(4) * 48000)} "GET ${page(pick)} HTTP/1.1"` }],
        },
    };
}

const tooLarge = (domain: string, connection: number, bytes: number, last: number) => `[error] 1284#1284: *${connection} client intended to send too large body: ${bytes} bytes, client: 203.0.113.${last}, server: ${domain}, request: "POST /api/photos HTTP/1.1"\n`;

/** The release and the change of nginx, as they were typed. */
export function shopVisits(shop: OnlineShop): Record<"web-01" | "api-01", () => Visit[]> {
    const { name, domain, by, from, to, texts, deployed, deployedApi, nginxChanged } = shop;
    const release = { who: by, registry: registryOf(shop), from, to, title: texts.deploy };
    const config = `${name}.conf`;
    const line = nginxConf(shop, false).split("\n").indexOf(LIMIT.before) + 1;
    return {
        "web-01": () => [
            deploy(release, "web-01", deployed, `/srv/${name}`, { web: name }, ["curl -s http://127.0.0.1:3000/version", `{"version":"${to}"}\n`]),
            visit("web-01", by, nginxChanged - 74, "platypus", [
                [7, "tail -n 3 /var/log/nginx/error.log", tooLarge(domain, 90211, 11534336, 41) + tooLarge(domain, 90764, 9437184, 17) + tooLarge(domain, 91150, 12582912, 41)],
                [21, `cd /etc/nginx/conf.d && cp ${config} /tmp/${config}`],
                [12, `grep -n body_size ${config}`, `${line}:${LIMIT.before}\n`],
                [32, `sed -i 's/body_size 8m/body_size 20m/' ${config}`],
                [5, `diff /tmp/${config} ${config}`, `${line}c${line}\n< ${LIMIT.before}\n---\n> ${LIMIT.after}\n`],
                [9, "nginx -t", "nginx: the configuration file /etc/nginx/nginx.conf syntax is ok\nnginx: configuration file /etc/nginx/nginx.conf test is successful\n"],
                [6, "systemctl reload nginx"],
                [8, `curl -sI https://${domain}/ | head -n 1`, "HTTP/1.1 200 OK\n"],
                [7, "exit"],
            ], { title: texts.nginx }),
        ],
        "api-01": () => [deploy(release, "api-01", deployedApi, "/srv/api", Object.fromEntries(SERVICES.map((s) => [s, s])), ["curl -s http://127.0.0.1:8080/health", '{"status":"ok"}\n'])],
    };
}

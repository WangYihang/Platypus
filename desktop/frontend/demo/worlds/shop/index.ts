// An online shop for bicycle parts: docs/design/browser-demo.md.

import { outageOf } from "../../world/clock";
import { NIGHTLY } from "../../world/parts/backup";
import type { World } from "../../world/contract";
import { known, machine } from "../../world/machines";
import { ENGLISH } from "../../world/systems/windows_texts";
import { DAY, GB, HOUR, MINUTE, OPENED } from "../../world/time";
import { NEW_VERSION, RESTARTED_WEB_02, office } from "./events";
import { HOSTS } from "./hosts";
import { nginxConf } from "../../world/parts/online_shop";
import { fullDisk, halfRelease, passwordLogins } from "../../world/parts/stories";
import { SHOP } from "./online_shop";
import { ADA, BEN, CHLOE } from "./people";
import { ROLES } from "./roles";
import { SCRIPTS } from "./scripts";
import { VISITS } from "./visits";

const PEOPLE = [ADA, BEN, CHLOE];
const expected = known(ADA);

export const shop: World = {
    language: "en", clock: office, hostClock: { timezone: "UTC", name: "UTC" }, networks: { "192.0.2": 0, "198.51.100": 100, "203.0.113": 200, "192.168.1": 215 }, windows: ENGLISH,
    people: PEOPLE, visitor: ADA, roles: ROLES,
    projects: [{
        id: "office", name: "Office", people: PEOPLE, hosts: HOSTS, visits: VISITS,
        relayed: { through: "files-01", instead: "db-02", ...outageOf(office), hosts: ["mail-01", "win-office", "mac-design"], only: ["mail-01"] },
        network: { dns: "192.0.2.53", office: "198.51.100.0/24", servers: "192.0.2.0/24" },
        watched: [{ path: "/etc/nginx/conf.d", severity: "medium" }, { path: "/etc/haproxy", severity: "medium" }],
        former: { "web-01:/etc/nginx/conf.d/shop.conf": () => nginxConf(SHOP, false) },
        backups: [
            { id: "nightly-share", name: "Nightly copy of the share", path: `${NIGHTLY}/share-*.tar.gz`, tag: "role=files", max_age_sec: DAY, min_size: GB },
            { id: "shop-dump", name: "Dump of the shop database", path: "/var/lib/postgresql/backup/shop-*.dump", tag: "role=db", max_age_sec: 26 * HOUR, min_size: GB },
        ],
        busyRule: { name: "Shop servers busy", tag: "role=web" }, channel: "Phone of ada", inspection: "Weekly baseline",
        displays: [{ name: "Reception", names: false, from: "198.51.100.64" }],
        // Of two of them nobody has said yet what they are.
        machines: [
            machine("192.0.2.1", { router: true, quiet: 11 }), expected("192.0.2.53", "DNS of the provider", 176, { quiet: 23 }), machine("192.0.2.99", { firstSeen: OPENED - 3 * DAY - 9341, quiet: 17 * MINUTE }),
            machine("198.51.100.1", { router: true, quiet: 9 }), expected("198.51.100.70", "Printer, 2nd floor", 175, { quiet: 26 * MINUTE }), expected("198.51.100.71", "Label printer of the warehouse", 175, { quiet: 7 * MINUTE }), expected("198.51.100.81", "Camera at the loading dock", 88, { firstSeen: OPENED - 88 * DAY - 8011, quiet: 51 }),
            expected(ADA.ip, "Laptop of ada", 141, { mac: "02:00:5e:00:53:4d", madeUp: true, quiet: 3 * MINUTE }), expected(BEN.ip, "Computer of ben", 141, { quiet: 95 }), machine("198.51.100.112", { mac: "02:00:5e:00:53:70", madeUp: true, firstSeen: OPENED - DAY - 7 * HOUR - 1290, quiet: 5 * HOUR + 771 }),
            machine("203.0.113.1", { router: true, quiet: 14 }), machine("192.168.1.1", { router: true, quiet: 12 }), expected("192.168.1.23", "Tablet at the desk of the pickup point", 118, { firstSeen: OPENED - 121 * DAY, quiet: 4 * MINUTE }),
        ],
        tasks: [
            { who: ADA, at: office.workday(6, "08:51:33"), command: "ls -l /run/reboot-required", tag: "env=prod" },
            { who: ADA, at: office.workday(3, "09:14:06"), command: "grep PasswordAuthentication /etc/ssh/sshd_config" },
            { who: BEN, at: office.workday(1, "13:27:51"), command: "docker ps", tag: "role=web" },
        ],
        scripts: SCRIPTS,
        mutes: [
            { who: BEN, made: RESTARTED_WEB_02 - 4 * MINUTE, from: RESTARTED_WEB_02 - 4 * MINUTE, to: RESTARTED_WEB_02 + 56 * MINUTE, ended: { who: BEN, at: RESTARTED_WEB_02 + 9 * MINUTE }, tag: "role=web", reason: "Restart of web-02 with the new kernel" },
            { who: ADA, made: office.workday(1, "16:20:14"), from: office.at(-2, "19:00:00"), to: office.at(-2, "22:00:00"), tag: "env=office", reason: "New switch in the office" },
        ],
        reports: [{ who: BEN, at: office.workday(4, "14:36:12"), host: "web-01" }, { who: BEN, at: office.workday(4, "14:52:47"), host: "files-01" }],
        tunnel: { targets: [["db-01", 5432], ["metrics-01", 9090]], open: { who: BEN, through: "api-01" } },
        archived: { name: "web-old", ip: "192.0.2.10", like: "web-01", reason: "Replaced by web-01 and web-02" },
        awaited: { name: "edge-sp", arch: "arm64" },
    }],
    // Two plugins that only the shop needs.
    index: {
        author: "The shop",
        plugins: [
            { id: "com.example.shop-orders", name: "Shop orders", version: "1.4.0", entry: "shop_orders.wasm", description: "How many orders wait, and how old the oldest one is, from the API of the shop on the same host.", capabilities: [{ family: "net.dial", hosts: ["127.0.0.1:8080"] }] },
            { id: "com.example.label-printer", name: "Label printer", version: "0.9.2", entry: "label_printer.wasm", description: "The state of the label printer at a pickup point, and the jobs that wait for it.", capabilities: [{ family: "exec", commands: ["/usr/bin/lpstat"] }] },
        ],
    },
    tokens: ["Assistant on the laptop", "Weekly list of the hosts", "Assistant, first try"],
    reportPDF: { host: "files-01", made: "2026-12-24", load: () => import("./files-01.pdf?inline") },
    stories: [
        fullDisk("files-01", "Try it: files-01 is nearly full. Find the old backup."),
        passwordLogins("mail-01", "Next: mail-01 accepts passwords. Change the settings of sshd in the terminal."),
        halfRelease("web-02", NEW_VERSION, "Next: web-02 has the old version of the shop. Update the container in /srv/shop."),
    ],
};

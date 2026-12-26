// A group that makes pumps and valves, invented: docs/design/browser-demo.md.

import { outageOf } from "../../world/clock";
import type { ProjectData, World } from "../../world/contract";
import { known, machine } from "../../world/machines";
import { NIGHTLY } from "../../world/parts/backup";
import { nginxConf } from "../../world/parts/online_shop";
import { fullDisk, halfRelease, passwordLogins, stoppedService } from "../../world/parts/stories";
import { CHINESE } from "../../world/systems/windows_texts_zh";
import { DAY, GB, HOUR, MINUTE, OPENED } from "../../world/time";
import { CENTRE_ROLES } from "./centre";
import { COMMERCE_ROLES } from "./commerce";
import { NEW_VERSION, office } from "./events";
import { CENTRE, COMMERCE, PLANT } from "./hosts";
import { GROUP } from "./name";
import { MALL } from "./online_shop";
import { CHEN, LI, ZHAO, ZHOU } from "./people";
import { PLANT_ROLES } from "./plant";
import { DISK_SPACE, MALL_VERSION } from "./scripts";
import { CENTRE_VISITS, COMMERCE_VISITS, PLANT_VISITS } from "./visits";

const expected = known(CHEN);
const inspection = "每周基线检查";
const channel = "信息中心值班手机";

const centre: ProjectData = {
    id: "centre", name: "集团信息中心", people: [CHEN, LI, ZHOU], hosts: CENTRE, visits: CENTRE_VISITS,
    network: { dns: "10.10.1.5", ntp: "10.10.1.1", office: "10.10.2.0/24", servers: "10.10.1.0/24" },
    watched: [{ path: "/etc/nginx/conf.d", severity: "medium" }, { path: "/etc/rsyncd.conf", severity: "medium" }], former: {},
    backups: [
        { id: "finance-dump", name: "财务数据库备份", path: "/var/lib/pgsql/backup/finance-*.dump", tag: "role=findb", max_age_sec: 26 * HOUR, min_size: GB },
        { id: "finance-copy", name: "财务数据库异机副本", path: "/srv/backup/finance/finance-*.dump", tag: "role=backup", max_age_sec: 26 * HOUR, min_size: GB },
    ],
    busyRule: { name: "办公系统繁忙", tag: "role=oa" }, channel, inspection,
    displays: [{ name: "一楼大厅", names: false, from: "10.10.2.31" }],
    machines: [
        machine("10.10.1.1", { router: true, quiet: 11 }), expected("10.10.1.60", "机房温湿度监测", 210, { quiet: 47 }), expected("10.10.1.71", "存储设备管理口", 210, { quiet: 2 * MINUTE }), machine("10.10.1.99", { firstSeen: OPENED - 3 * DAY - 9341, quiet: 17 * MINUTE }),
    ],
    tasks: [
        { who: CHEN, at: office.workday(6, "08:47:19"), command: "uname -r", tag: "env=prod" },
        { who: CHEN, at: office.workday(2, "09:21:55"), command: "grep PasswordAuthentication /etc/ssh/sshd_config" },
    ],
    reports: [{ who: LI, at: office.workday(4, "15:08:31"), host: "fin-db-01" }],
    scripts: [DISK_SPACE],
    tunnel: { targets: [["fin-db-01", 5432]] },
    archived: { name: "oa-old", ip: "10.10.1.10", like: "oa-01", reason: "已由 oa-01 替代" },
};

const plant: ProjectData = {
    id: "plant", name: "生产基地", people: [CHEN, LI, ZHAO, ZHOU], hosts: PLANT, visits: PLANT_VISITS,
    relayed: { through: "mes-01", instead: "files-01", ...outageOf(office), hosts: ["line-01", "line-02", "qc-01"], only: ["qc-01"] },
    network: { dns: "10.10.1.5", ntp: "10.20.1.1", office: "10.20.0.0/16", servers: "10.20.1.0/24" },
    watched: [{ path: "/etc/nginx/conf.d", severity: "medium" }], former: {},
    backups: [
        { id: "nightly-share", name: "图纸夜间备份", path: `${NIGHTLY}/share-*.tar.gz`, tag: "role=files", max_age_sec: DAY, min_size: GB },
        { id: "mes-dump", name: "生产管理数据库备份", path: "/var/lib/pgsql/backup/mes-*.dump", tag: "role=mes", max_age_sec: 26 * HOUR, min_size: GB },
    ],
    busyRule: { name: "生产管理系统繁忙", tag: "role=mes" }, channel, inspection,
    displays: [{ name: "值班室", names: true, from: "10.20.8.52" }, { name: "二号车间入口", names: false, from: "10.20.8.53" }],
    machines: [
        machine("10.20.1.1", { router: true, quiet: 9 }), machine("10.20.8.1", { router: true, quiet: 13 }), expected("10.20.8.31", "一号线控制器", 190, { quiet: 4 }), expected("10.20.8.32", "二号线控制器", 190, { quiet: 6 }), expected("10.20.8.41", "三坐标测量机", 190, { quiet: 38 }), expected("10.20.8.51", "车间看板", 122, { quiet: 21 }),
        machine("10.20.8.112", { mac: "02:00:5e:00:53:70", madeUp: true, firstSeen: OPENED - DAY - 7 * HOUR - 1290, quiet: 5 * HOUR + 771 }), machine("192.168.10.1", { router: true, quiet: 12 }), expected("192.168.10.21", "宣城厂区控制器", 150, { quiet: 4 * MINUTE }),
    ],
    tasks: [{ who: CHEN, at: office.workday(3, "09:05:42"), command: "df -h", tag: "env=prod" }],
    mutes: [
        { who: ZHAO, made: office.workday(9, "11:48:27"), from: office.workday(9, "12:00:00"), to: office.workday(9, "14:00:00"), ended: { who: ZHAO, at: office.workday(9, "13:06:51") }, tag: "role=line", reason: "更换车间交换机" },
        { who: ZHAO, made: office.workday(1, "16:42:05"), from: office.at(-2, "22:00:00"), to: office.at(-3, "02:00:00"), tag: "role=line", reason: "产线停机检修" },
    ],
    reports: [{ who: LI, at: office.workday(4, "14:36:12"), host: "files-01" }],
    scripts: [DISK_SPACE],
    tunnel: { targets: [["mes-01", 5432]], open: { who: ZHAO, through: "mes-01" } },
    awaited: { name: "line-03", arch: "amd64" },
};

const commerce: ProjectData = {
    id: "commerce", name: "电商业务", people: [CHEN, LI, ZHOU], hosts: COMMERCE, visits: COMMERCE_VISITS,
    network: { dns: "198.51.100.2", office: "10.10.2.0/24", servers: "198.51.100.0/24" },
    watched: [{ path: "/etc/nginx/conf.d", severity: "medium" }, { path: "/etc/haproxy", severity: "medium" }],
    former: { "web-01:/etc/nginx/conf.d/mall.conf": () => nginxConf(MALL, false) },
    backups: [{ id: "mall-dump", name: "商城数据库备份", path: "/var/lib/postgresql/backup/mall-*.dump", tag: "role=db", max_age_sec: 26 * HOUR, min_size: GB }],
    busyRule: { name: "商城服务器繁忙", tag: "role=web" }, channel, inspection,
    displays: [],
    machines: [
        machine("198.51.100.1", { router: true, quiet: 14 }), expected("198.51.100.2", "云服务商 DNS", 176, { quiet: 23 }), machine("203.0.113.1", { router: true, quiet: 12 }), machine("10.10.2.1", { router: true, quiet: 8 }),
        expected("10.10.2.70", "二楼打印机", 175, { quiet: 26 * MINUTE }), expected(CHEN.ip, "陈思远的电脑", 141, { mac: "02:00:5e:00:53:4d", madeUp: true, quiet: 3 * MINUTE }), expected(LI.ip, "李文静的电脑", 141, { quiet: 95 }),
    ],
    tasks: [{ who: LI, at: office.workday(1, "13:31:26"), command: "docker ps", tag: "role=web" }],
    reports: [{ who: LI, at: office.workday(4, "16:20:58"), host: "web-01" }],
    scripts: [DISK_SPACE, MALL_VERSION],
    tunnel: { targets: [["db-01", 5432]], open: { who: LI, through: "api-01" } },
    awaited: { name: "web-03", arch: "amd64" },
};

export const group: World = {
    language: "zh", clock: office, hostClock: { timezone: "Asia/Shanghai", name: "CST" }, windows: CHINESE,
    networks: { "10.10.1": 0, "10.10.2": 72, "10.20.1": 0, "10.20.8": 100, "192.168.10": 220, "198.51.100": 0, "203.0.113": 160 },
    people: [CHEN, LI, ZHAO, ZHOU], visitor: CHEN, roles: { ...CENTRE_ROLES, ...PLANT_ROLES, ...COMMERCE_ROLES }, projects: [centre, plant, commerce],
    index: {
        author: `${GROUP}信息中心`,
        plugins: [
            { id: "com.example.line-status", name: "产线采集状态", version: "1.2.0", entry: "line_status.wasm", description: "从本机的采集服务读取各工位的连接状态和最近一次上传的时间。", capabilities: [{ family: "net.dial", hosts: ["127.0.0.1:4840"] }] },
            { id: "com.example.mall-orders", name: "商城订单", version: "1.0.3", entry: "mall_orders.wasm", description: "从本机的订单服务读取待处理订单的数量和最早一笔的时间。", capabilities: [{ family: "net.dial", hosts: ["127.0.0.1:8080"] }] },
        ],
    },
    tokens: ["个人电脑上的助手", "每周主机清单", "助手（首次试用）"],
    reportPDF: { host: "files-01", made: "2026-12-24", load: () => import("./files-01.pdf?inline") },
    stories: [
        fullDisk("files-01", "试一试：files-01 的磁盘空间不足，请找出旧的备份。"),
        stoppedService("line-02", "LineCollector", "再试一试：二号线没有数据，请在 line-02 上启动采集服务。"),
        passwordLogins("jump-01", "再试一试：jump-01 允许密码登录，请在终端中修改 sshd 的配置。"),
        halfRelease("web-02", NEW_VERSION, "再试一试：web-02 仍是旧版本，请在 /srv/mall 中更新容器。"),
    ],
};

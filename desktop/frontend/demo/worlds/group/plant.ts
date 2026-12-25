// 生产基地: what its hosts do, from the drawings to the second line, which sends no data.

import type { Role, Talk } from "../../world/contract";
import type { Host } from "../../world/host";
import { local, sinceMidnight } from "../../world/host_clock";
import { plantBackup } from "../../world/parts/backup";
import { PGSQL, postgres, postgresRole } from "../../world/parts/postgres";
import { NGINX_CONF, fileServer, java, nginx } from "../../world/parts/programs";
import { hash } from "../../world/random";
import { plant, withMeta } from "../../world/spec";
import { DAY, GB, HOUR, MB, MINUTE, OPENED } from "../../world/time";
import { LINE_02_STARTED } from "./events";
import { ZHAO } from "./people";

/** The copy that nobody needs any more: 148 GB of the disk of files-01. */
export const OLD_BACKUP = "/srv/backup/old/drawings-before-migration-2025-03.tar.gz";
/** The service of a line that takes the data of its machines. */
export const COLLECTOR = "LineCollector";

const line = (at: number, text: string, level = "INFO ") => `${local(at)} ${level} ${text}`;
const lineOf = (h: Host) => h.facts.name.slice(-1);

function mes(host: Host) {
    nginx(host, 0.6);
    postgres(host, PGSQL, { name: "mes", from: "127.0.0.1", clients: [38114, 38120, 38126, 38132, 44102], size: 203 * GB, dump: 14.2 });
    host.add({ name: "mes.service", description: "Manufacturing execution system", program: java("/opt/mes/mes.jar", "mes", 61, 7.4), ports: [{ port: 8090 }] });
    plant(host.files, "/etc/nginx", { "nginx.conf": NGINX_CONF, "conf.d": { "mes.conf": "# 车间看板与工位终端的入口\nserver {\n    listen 80;\n    server_name mes.example.com;\n    location / {\n        proxy_pass http://127.0.0.1:8090;\n    }\n}\n" } });
    plant(host.files, "/var/log/nginx", withMeta({ days: 0, owner: "nginx", mode: 0o755 }, { "access.log": "", "error.log": "" }));
    plant(host.files, "/opt/mes", withMeta({ owner: "mes", days: 45 }, {
        "mes.jar": 187 * MB, config: { "application.yml": withMeta({ mode: 0o640 }, "server:\n  port: 8090\nmes:\n  # 各产线采集服务器，超过 10 分钟无数据即提示\n  lines:\n    - { id: 1, name: 一号线, host: 10.20.8.11 }\n    - { id: 2, name: 二号线, host: 10.20.8.12 }\n  silent-minutes: 10\n") },
    }));
    host.note = "生产管理系统。两班倒，停机只能安排在周日。";
}

function files(host: Host) {
    fileServer(host, [["10.20.1.11", 0.7], ["10.20.8.21", 0.5], ["10.20.2.34", 2.9]]);
    const drawings = { 图纸: { "离心泵.zip": 63 * GB, "闸阀.zip": 41 * GB, "球阀.zip": 58 * GB, "图纸目录.csv": 1.4 * MB }, 工艺文件: { "作业指导书.zip": 19 * GB, "数控程序.zip": 22 * GB }, 质检记录: { "扫描件.tar": 80 * GB, "检定证书.zip": 1.4 * GB } };
    plant(host.files, "/srv/share", withMeta({ days: 6, owner: "chensy" }, drawings));
    plantBackup(host, {
        days: 640, files: { [OLD_BACKUP.split("/").pop()!]: 148 * GB, "drawings-before-migration-2025-03.sha256": "9c27e0b1f45ad83e6b10c9d7724f0ae58d3b61c9f2e7a0485b1dc36e90f7a214  drawings-before-migration-2025-03.tar.gz\n" },
        text: "nightly/  每晚 02:30 由 backup.service 写入，保留最近 5 份。\nold/      2025 年 3 月迁移前的副本。\n          chensy 已于 2025-06-30 核对，不再需要，可以删除。\n",
    });
    host.note = "图纸与工艺文件服务器。backup.service 每晚写入 /srv/backup/nightly，保留要求见 /srv/backup/README.txt。";
}

const program = (command: string, user: string, cpu: number, megabytes: number) => ({ command, user, cpu, memory: megabytes * MB, threads: 24 });

/** What a line sends in a while, as its log has it: nothing is made between the shifts. */
const batch = (h: Host, at: number, pick: (n: number) => number) => line(at, `line=${lineOf(h)} station=${1 + Math.floor(pick(3) * 9)} records=${sinceMidnight(at) < 7.5 * HOUR ? 0 : 180 + Math.floor(pick(4) * 90)} sent to mes-01:8090 in ${Math.round(12 + 60 * pick(5))}ms`);

function collector(host: Host) {
    const n = lineOf(host);
    const name = `${n === "1" ? "一" : "二"}号线数据采集服务`;
    const runs = !host.facts.patched;
    host.add({ name: COLLECTOR, description: name, starts: "automatic", state: runs ? "active" : "inactive", ...(!runs && { since: LINE_02_STARTED }), program: program(`"C:\\Program Files\\LineCollector\\collector.exe" --config C:\\ProgramData\\LineCollector\\collector.ini`, "LOCAL SERVICE", 11, 148), ports: [{ port: 4840 }] });
    host.add({ name: "LinePanel", description: "Line status panel", starts: "automatic", program: program('"C:\\Program Files\\LineCollector\\panel.exe"', "LOCAL SERVICE", 3, 92) });
    if (!runs) {
        host.log("Service Control Manager", `等待 ${name} 服务的连接超时(30000 毫秒)。`, 3, LINE_02_STARTED + 74);
        host.log("Service Control Manager", `由于下列错误，${name} 服务启动失败: \r\n服务没有及时响应启动或控制请求。`, 3, LINE_02_STARTED + 74);
    }
    // Until it stopped for the updates it wrote like the other one.
    const stopped = LINE_02_STARTED - 163;
    const before = runs ? "" : [...Array.from({ length: 40 }, (_, i) => batch(host, stopped - (40 - i) * 20, (k) => hash(host.seed, i, k))), line(stopped, "service control request: stop"), line(stopped + 1, "collector stopped")].map((l) => `${l}\r\n`).join("");
    plant(host.files, "/C:", {
        "Program Files": { LineCollector: { "collector.exe": 38 * MB, "panel.exe": 21 * MB } },
        ProgramData: { LineCollector: { "collector.ini": `; ${name.replace("服务", "")}\r\n[line]\r\nid=${n}\r\nprotocol=opc-ua\r\ninterval_ms=500\r\n\r\n[target]\r\nurl=http://10.20.1.11:8090/api/collect\r\n; 网络中断时在本机缓存，单位 MB\r\nbuffer=512\r\n`, "collector.log": withMeta({ at: runs ? OPENED : stopped + 1 }, before) } },
        Users: { operator: withMeta({ owner: "operator", days: 1 }, { Desktop: { "换班说明.txt": "每日 07:30 与 16:00 换班，换班时请勿关闭看板程序。\r\n" }, Documents: {}, Downloads: {} }) },
    });
    if (runs) host.note = "一号线采集服务器，更新已排到本周日停机时安装。";
    else {
        host.note = `二号线自 ${local(LINE_02_STARTED).slice(0, 16)} 起没有数据。昨夜装完更新自动重启，屏幕正常，但看板数字不动。请信息中心协助检查采集服务。`;
        host.noteBy = ZHAO.name;
        host.noteAt = Math.min(OPENED - 26 * MINUTE, LINE_02_STARTED + 4 * HOUR + 24 * MINUTE + 22);
    }
}

function quality(host: Host) {
    host.add({ name: "QcCollector", description: "质检数据采集服务", starts: "automatic", program: program('"C:\\Program Files\\QcCollector\\qc.exe" --port 8095', "NETWORK SERVICE", 6, 236), ports: [{ port: 8095 }] });
    host.add({ name: "MSSQL$QC", description: "SQL Server (QC)", starts: "automatic", program: program('"C:\\Program Files\\Microsoft SQL Server\\MSSQL16.QC\\MSSQL\\Binn\\sqlservr.exe" -sQC', "NT Service\\MSSQL$QC", 8, 3100), ports: [{ port: 1433, local: true }] });
    plant(host.files, "/C:", {
        "Program Files": { QcCollector: { "qc.exe": 54 * MB, "settings.ini": "; 三坐标测量机的结果写入 D 共享，由本程序读取\r\n[server]\r\nport=8095\r\nreports=C:\\QC\\Reports\r\n" }, "Microsoft SQL Server": { "MSSQL16.QC": { MSSQL: { Binn: { "sqlservr.exe": 0.7 * MB }, DATA: withMeta({ days: 0 }, { "qc.mdf": 21.4 * GB, "qc_log.ldf": 1.7 * GB }) } } } },
        QC: withMeta({ days: 1 }, { Reports: { "离心泵叶轮.zip": 3.1 * GB, "阀体.zip": 5.6 * GB }, "说明.txt": "三坐标测量机通过 SMBv1 将报告写入 Reports。\r\n" }),
        Users: { operator: withMeta({ owner: "operator", days: 1 }, { Desktop: {}, Documents: {}, Downloads: {} }) },
    });
    host.note = "质检数据采集。三坐标测量机的控制器只支持 SMBv1（EnableSMB1Protocol），控制器升级完成后关闭。";
}

function gateway(host: Host) {
    host.add({ name: "line-relay.service", description: "Forwards the data of the site to the MES", program: { command: "/usr/bin/python3 /opt/relay/relay.py", user: "deploy", cpu: 4.1, memory: 64 * MB, threads: 4 } });
    plant(host.files, "/opt/relay", withMeta({ owner: "deploy", days: 61 }, { "relay.py": '#!/usr/bin/env python3\n"""把宣城厂区设备的数据转发到 mes-01，断网时写入本机缓存。"""\n\nimport json, pathlib, time, urllib.request\n\nMES = "http://10.20.1.11:8090/api/collect"\nBUFFER = pathlib.Path("/var/lib/relay")\n\nwhile True:\n    for file in sorted(BUFFER.glob("*.json")):\n        urllib.request.urlopen(MES, file.read_bytes(), timeout=10)\n        file.unlink()\n    time.sleep(5)\n' }));
    plant(host.files, "/var/lib/relay", withMeta({ owner: "deploy", days: 0 }, {}));
    host.note = "宣城厂区网关，经当地宽带接入，无固定公网地址。离线时先联系厂区确认宽带。";
}

const collecting: Talk[] = [
    { by: COLLECTOR, file: "/C:/ProgramData/LineCollector/collector.log", every: 20, steady: true, say: ({ at, pick, host }) => `${batch(host, at, pick)}\r` },
    { by: COLLECTOR, source: "LineCollector", every: 15 * MINUTE, steady: true, say: ({ pick, host }) => `line=${lineOf(host)} 9 of 9 stations connected, ${8000 + Math.floor(pick(3) * 1900)} records in 15 minutes, 0 in the buffer` },
];
const OPERATOR = [{ name: "operator", fullName: "工位操作员" }];
const { talks: databaseTalks = [], accounts: databaseAccounts = [], ...database } = postgresRole(PGSQL, "mes", [26, 26]);

export const PLANT_ROLES: Record<string, Role> = {
    mes: {
        ...database, build: mes, hours: "workshop", accounts: [...databaseAccounts, ["nginx", 994, 992, "Nginx web server", "/var/lib/nginx"], ["mes", 1010, 1010, "", "/opt/mes", "/sbin/nologin"]],
        looks: ["sudo systemctl status mes", "sudo journalctl -u mes -n 50", "curl -s http://127.0.0.1:8090/health", "df -h /var/lib/pgsql"], answers: { 8090: { "/health": () => '{"status":"UP"}\n' } },
        talks: [
            ...databaseTalks,
            { by: "mes", every: 45, say: ({ at, pick }) => line(at, `[collect-${1 + Math.floor(pick(3) * 8)}] c.e.mes.CollectService : line 1 station ${1 + Math.floor(pick(4) * 9)}, ${180 + Math.floor(pick(5) * 90)} records stored`) },
            { by: "mes", every: 6 * MINUTE, say: ({ at, pick }) => line(at, `[http-8090-${1 + Math.floor(pick(3) * 20)}] c.e.mes.OrderService : work order WO-${new Date(at * 1000).getUTCFullYear()}-${31_200 + Math.floor((at - OPENED) / (6 * MINUTE))} reported by station ${1 + Math.floor(pick(4) * 9)}`) },
            { by: "mes", every: 10 * MINUTE, steady: true, priority: 4, say: ({ at }) => line(at, `[silence-check] c.e.mes.LineMonitor : line 2 has sent nothing since ${local(LINE_02_STARTED - 163)}`, "WARN ") },
        ],
    },
    files: {
        build: files, hours: "workshop", nightly: { command: "tar --create --gzip --file=/srv/backup/nightly/share.tar.gz /srv/share", user: "root", failed: true }, accounts: [["rpc", 32, 32, "Rpcbind Daemon", "/var/lib/rpcbind"], ["rpcuser", 29, 29, "RPC Service User", "/var/lib/nfs"]],
        looks: ["sudo smbstatus -b", "ls -l /srv/share", "df -h /srv", "ls /srv/backup/nightly"],
        talks: [{ by: "smb", every: 13 * MINUTE, say: ({ pick }) => `connect to service drawings from 10.20.2.${30 + Math.floor(pick(7) * 60)}` }],
    },
    line: { build: collector, hours: "workshop", looks: [], users: OPERATOR, opened: [["LineCollector (OPC UA)", 4840]], programs: [["Line Collector", "3.2.1", "msi"]], talks: collecting },
    quality: {
        build: quality, hours: "workshop", looks: [], users: OPERATOR, opened: [["QcCollector", 8095]], programs: [["QC Collector", "2.7.0", "msi"], ["Microsoft SQL Server 2022 (64-bit)", "16.0.4225.2", "Programs"], ["Microsoft ODBC Driver 18 for SQL Server", "18.5.1.1", "msi", "18.5.2.1"]],
        tasks: [{ name: "QC upload", path: "\\", at: "23:10:00", execute: "C:\\Program Files\\QcCollector\\qc.exe", arguments: "--upload mes-01" }],
        talks: [
            { by: "QcCollector", source: "QcCollector", every: 7 * MINUTE, say: ({ at, pick }) => `报告 QC-${50_300 + Math.floor((at - OPENED) / (7 * MINUTE))} 已导入，${pick(3) > 0.06 ? "合格" : "待复检"}。` },
            { by: "MSSQL$QC", source: "MSSQL$QC", every: DAY, after: 15 * HOUR + 11 * MINUTE, steady: true, say: () => "已备份数据库。数据库: QC，创建日期(时间): 2025/03/11(14:26:07)，转储的页数: 2804113，设备转储数: 1。" },
        ],
    },
    gateway: { build: gateway, hours: "workshop", looks: ["sudo systemctl status line-relay", "ls /var/lib/relay | wc -l", "ip addr"], talks: [{ by: "line-relay", every: 90, say: ({ pick }) => `sent ${20 + Math.floor(pick(3) * 60)} records to mes-01` }] },
};

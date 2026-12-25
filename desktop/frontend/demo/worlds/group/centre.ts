// 集团信息中心: what its hosts do.

import type { Role } from "../../world/contract";
import { night } from "../../world/parts/backup";
import type { Host } from "../../world/host";
import { dateOf, local } from "../../world/host_clock";
import { PGSQL, postgres, postgresRole } from "../../world/parts/postgres";
import { NGINX_CONF, java, nginx } from "../../world/parts/programs";
import { hash } from "../../world/random";
import { plant, withMeta } from "../../world/spec";
import { DAY, GB, MB, MINUTE, OPENED } from "../../world/time";
import { GROUP } from "./name";

const YEAR = new Date(OPENED * 1000).getUTCFullYear();
/** Somebody in the offices. */
const colleague = (n: number) => `10.10.2.${20 + Math.floor(n * 180)}`;
const proxy = (name: string, port: number) => `# ${GROUP}信息中心\nserver {\n    listen 443 ssl;\n    server_name ${name}.example.com;\n    ssl_certificate /etc/nginx/ssl/${name}.pem;\n    ssl_certificate_key /etc/nginx/ssl/${name}.key;\n    location / {\n        proxy_pass http://127.0.0.1:${port};\n    }\n}\n`;

function web(host: Host, name: string, port: number) {
    nginx(host, 0.5);
    plant(host.files, "/etc/nginx", { "nginx.conf": NGINX_CONF, "conf.d": { [`${name}.conf`]: proxy(name, port) }, ssl: { [`${name}.pem`]: "-----BEGIN CERTIFICATE-----\nThe demo has no certificate here, only its dates.\n-----END CERTIFICATE-----\n", [`${name}.key`]: withMeta({ mode: 0o600 }, "The demo has no key here.\n") } });
    plant(host.files, "/var/log/nginx", withMeta({ days: 0, owner: "nginx", mode: 0o755 }, { "access.log": "", "error.log": "" }));
}

function oa(host: Host) {
    web(host, "oa", 8080);
    host.add({ name: "redis.service", description: "Redis persistent key-value database", program: { command: "/usr/bin/redis-server 127.0.0.1:6379", user: "redis", cpu: 1.4, memory: 310 * MB, threads: 5 }, ports: [{ port: 6379, local: true }] });
    host.add({ name: "oa.service", description: "Office automation system", program: java("/opt/oa/oa.jar", "oa", 46, 6.2), ports: [{ port: 8080, local: true }] });
    plant(host.files, "/opt/oa", withMeta({ owner: "oa", days: 72 }, {
        "oa.jar": 214 * MB, config: { "application.yml": withMeta({ mode: 0o640 }, "server:\n  port: 8080\noa:\n  # 附件目录，单个附件不超过 100 MB\n  attachments: /data/attachments\n  session-minutes: 30\n") }, "发布说明.txt": "6.4.2  调整公文流转的审批顺序；修复移动端附件预览。\n6.4.1  优化待办事项的加载。\n",
    }));
    plant(host.files, "/data", withMeta({ owner: "oa", days: 1 }, { attachments: { 公文: { [`${YEAR - 2}.zip`]: 71 * GB, [`${YEAR - 1}.zip`]: 84 * GB, [YEAR]: { "收文.zip": 38 * GB, "发文.zip": 22 * GB } }, 合同: { "扫描件.zip": 146 * GB }, 通知公告: { "图片.zip": 9.4 * GB } }, index: { "documents.idx": 31 * GB } }));
    host.note = "办公系统。附件存放在 /data/attachments，每晚由 backup-01 拉取。升级需提前一天在通知公告中发布停机时间。";
}

function finance(host: Host) {
    web(host, "finance", 8080);
    const command = "/usr/lib/jvm/jre/bin/java -Xms4g -Xmx8g -classpath /usr/share/tomcat/bin/bootstrap.jar:/usr/share/tomcat/bin/tomcat-juli.jar -Dcatalina.base=/usr/share/tomcat org.apache.catalina.startup.Bootstrap start";
    host.add({ name: "tomcat.service", description: "Apache Tomcat Web Application Container", program: { command, user: "tomcat", cpu: 34, memory: 5.1 * GB, threads: 74 }, ports: [{ port: 8080, local: true }] });
    plant(host.files, "/var/lib/tomcat/webapps", withMeta({ owner: "tomcat", days: 33 }, { "finance.war": 168 * MB, finance: { "WEB-INF": { "web.xml": 4200, lib: { "libs.jar": 151 * MB } } } }));
    plant(host.files, "/etc/tomcat", withMeta({ days: 33 }, { "server.xml": 7600, "finance.properties": withMeta({ mode: 0o640, owner: "tomcat" }, "# 财务数据库在 fin-db-01\ndb.url=jdbc:postgresql://10.10.1.31:5432/finance\ndb.user=finance\ndb.password=not-a-real-password\n") }));
    plant(host.files, "/var/log/tomcat", withMeta({ owner: "tomcat", days: 0 }, { "catalina.out": 37 * MB }));
    host.note = "财务系统。每月 1 日至 5 日为结账期，期间不升级、不重启。";
}

function findb(host: Host) {
    postgres(host, PGSQL, { name: "finance", from: "10.10.1.21", clients: [41208, 41214, 41220, 41226, 52118, 52124], size: 118 * GB, dump: 7.84 });
    host.note = "财务数据库，物理服务器。RAID 1 缺少一块磁盘，备件已采购，到货后利用夜间窗口更换。";
}

/** The other hosts are copied to it at night: seven days are kept. */
function backup(host: Host) {
    host.add({ name: "rsyncd.service", description: "fast remote file copy program daemon", program: { command: "/usr/bin/rsync --daemon --no-detach", user: "root", cpu: 0.02, memory: 6 * MB, threads: 1 }, ports: [{ port: 873 }] });
    const nights = (name: string, ending: string, gigabytes: number) =>
        Object.fromEntries([6, 5, 4, 3, 2, 1, 0].map((n) => [n, night(n) + 47 * MINUTE + Math.floor(500 * hash(host.seed, n, gigabytes))] as const).filter(([, at]) => at < OPENED)
            .map(([n, at]) => [`${name}-${dateOf(at)}.${ending}`, withMeta({ at }, Math.round((gigabytes - 0.03 * n + 0.02 * hash(n, 3)) * GB))]));
    plant(host.files, "/srv/backup", withMeta({ mode: 0o750 }, { "说明.txt": "finance/  财务数据库，每晚由 fin-db-01 推送，保留 7 天。\noa/       办公系统附件的增量备份，保留 7 天。\nmonthly/  每月 1 日的完整备份，保留 12 个月。\n", finance: nights("finance", "dump", 7.84), oa: nights("oa-attachments", "tar.gz", 11.6), monthly: { [`${YEAR - 1}.tar.gz`]: 311 * GB, [`${YEAR}.tar.gz`]: 287 * GB } }));
    plant(host.files, "/etc", { "rsyncd.conf": "# 仅允许服务器网段访问\nhosts allow = 10.10.1.0/24 10.20.1.0/24\nuse chroot = yes\n\n[finance]\n    path = /srv/backup/finance\n    read only = no\n\n[oa]\n    path = /srv/backup/oa\n    read only = no\n" });
}

function jump(host: Host) {
    plant(host.files, "/etc", { motd: "本机为运维跳板机，仅限授权人员使用，所有操作均有记录。\n" });
    plant(host.files, "/etc/ssh/sshd_config.d", { "README": "本目录的配置优先于 sshd_config，修改前请先登记。\n" });
    host.note = "运维跳板机，从外部访问内网的唯一入口。只允许使用密钥登录。";
}

/** On a domain controller a few services run that wait elsewhere. */
function domain(host: Host) {
    const [LSASS, SYSTEM32] = ["C:\\Windows\\System32\\lsass.exe", "C:\\Windows\\System32"];
    const add = (name: string, description: string, command: string, cpu: number, megabytes: number, ports: number[] = []) => {
        host.services.splice(0, host.services.length, ...host.services.filter((s) => s.name !== name));
        host.add({ name, description, starts: "automatic", program: { command, user: "SYSTEM", cpu, memory: megabytes * MB, threads: 23 }, ports: ports.map((port) => ({ port })) });
    };
    add("NTDS", "Active Directory Domain Services", LSASS, 2.6, 412, [389, 636]);
    add("Kdc", "Kerberos Key Distribution Center", LSASS, 0.4, 24, [88]);
    add("Netlogon", "Netlogon", LSASS, 0.06, 12);
    add("DNS", "DNS Server", `${SYSTEM32}\\dns.exe`, 1.1, 146, [53]);
    add("DFSR", "DFS Replication", `${SYSTEM32}\\dfsrs.exe`, 0.2, 38);
    add("ADWS", "Active Directory Web Services", "C:\\Windows\\ADWS\\Microsoft.ActiveDirectory.WebServices.exe", 0.05, 52, [9389]);
    plant(host.files, "/C:", { Windows: { NTDS: withMeta({ days: 0 }, { "ntds.dit": 0.41 * GB, "edb.log": 10 * MB }), SYSVOL: { domain: { Policies: {}, scripts: { "logon.cmd": "@echo off\r\nnet use P: \\\\files-01\\drawings /persistent:no\r\n" } } } } });
    host.note = "域控制器，同时提供内网 DNS。更新安排在每月第三个周六 21:00 之后。";
}

const JAVA_LOG = ({ at, level = "INFO", text }: { at: number; level?: string; text: string }) => `${local(at)}.${String((at * 37) % 1000).padStart(3, "0")}  ${level} ${text}`;
const NGINX_USER: NonNullable<Role["accounts"]>[number] = ["nginx", 994, 992, "Nginx web server", "/var/lib/nginx"];

export const CENTRE_ROLES: Record<string, Role> = {
    oa: {
        build: oa, hours: "office", certificate: { path: "/etc/nginx/ssl/oa.pem", name: "oa.example.com", daysLeft: 148 }, accounts: [NGINX_USER, ["redis", 993, 991, "Redis Database Server", "/var/lib/redis"], ["oa", 1010, 1010, "", "/opt/oa", "/sbin/nologin"]],
        looks: ["sudo systemctl status oa", "sudo journalctl -u oa -n 50", "df -h /data", "du -sh /data/attachments"],
        talks: [
            { by: "oa", every: 25, say: ({ at, pick }) => JAVA_LOG({ at, text: `[nio-8080-exec-${1 + Math.floor(pick(3) * 40)}] c.e.oa.web.AccessLog : ${["GET /todo", "GET /documents", "POST /documents/approve", "GET /notices", "GET /contacts"][Math.floor(pick(4) * 5)]} 200 ${Math.round(8 + 700 * pick(5) ** 4)}ms ${colleague(pick(6))}` }) },
            { by: "oa", every: 2 * 3600, priority: 4, say: ({ at, pick }) => JAVA_LOG({ at, level: "WARN", text: `[scheduling-1] c.e.oa.mail.MailSender : retry ${1 + Math.floor(pick(3) * 3)} for message ${40_000 + Math.floor(pick(4) * 9000)}: connection timed out` }) },
            { by: "nginx", file: "/var/log/nginx/access.log", every: 9, say: ({ at, pick }) => `${colleague(pick(3))} - - [${local(at)}] "GET /todo HTTP/1.1" 200 ${900 + Math.floor(pick(4) * 21_000)}` },
        ],
    },
    finance: {
        build: finance, hours: "office", certificate: { path: "/etc/nginx/ssl/finance.pem", name: "finance.example.com", daysLeft: 203 }, accounts: [NGINX_USER, ["tomcat", 53, 53, "Apache Tomcat", "/usr/share/tomcat"]],
        looks: ["sudo systemctl status tomcat", "sudo tail -n 50 /var/log/tomcat/catalina.out", "ls -l /var/lib/tomcat/webapps"],
        talks: [
            { by: "tomcat", every: 70, say: ({ at, pick }) => JAVA_LOG({ at, text: `[http-nio-8080-exec-${1 + Math.floor(pick(3) * 25)}] c.e.finance.VoucherService : voucher JZ-${YEAR}-${91_400 + Math.floor((at - OPENED) / 240)} posted` }) },
            { by: "tomcat", every: DAY, after: 17 * 3600 + 121, steady: true, say: ({ at }) => JAVA_LOG({ at, text: "[scheduler-1] c.e.finance.DailyBalance : daily balance finished, 0 differences" }) },
        ],
    },
    findb: { build: findb, hours: "office", ...postgresRole(PGSQL, "finance", [26, 26]) },
    backup: {
        build: backup, hours: "office", nightly: { command: "rsync --archive --delete rsync://oa-01/attachments /srv/backup/oa/current", user: "root" }, looks: ["ls -lt /srv/backup/finance", "df -h /srv", "du -sh /srv/backup/*", "sudo systemctl status rsyncd"],
        talks: [{ by: "rsyncd", every: DAY, after: 19 * 3600 + 17 * 60 + 8, steady: true, say: ({ pick }) => `sent 412 bytes  received ${8_417_000_000 + Math.floor(pick(3) * 9_000_000)} bytes  total size ${8_418_300_000 + Math.floor(pick(4) * 9_000_000)}` }],
    },
    jump: { build: jump, hours: "office", open: true, looks: ["last -n 20", "sudo journalctl -u ssh -n 50", "who", "cat /etc/motd"] },
    domain: {
        build: domain, hours: "office", looks: [], opened: [["Active Directory Domain Controller - LDAP (TCP-In)", 389], ["Kerberos Key Distribution Center (TCP-In)", 88], ["DNS (TCP, Incoming)", 53]],
        talks: [{ by: "DNS", source: "DNS Server", every: DAY, after: 16 * 3600 + 344, steady: true, say: () => "DNS 服务器已完成对区域 example.com 的清理。" }, { by: "Netlogon", source: "NETLOGON", every: 9 * 3600, priority: 4, say: ({ pick }) => `来自计算机 GS-${100 + Math.floor(pick(3) * 220)} 的会话设置失败，因为安全数据库中不包含该计算机的信任帐户。` }],
    },
};

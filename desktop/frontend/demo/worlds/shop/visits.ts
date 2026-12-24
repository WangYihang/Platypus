// What ada and ben did in the terminal, command by command.

import { nightlyFile } from "../../world/backup";
import { type Visit, visit } from "../../world/visits";
import { CI_LOST, DEPLOYED, DEPLOYED_API, NEW_VERSION, NGINX_CHANGED, OLD_VERSION, PASSWORDS_ALLOWED, office } from "./events";
import { ADA, BEN } from "./people";

const SHOP_BEFORE = "    client_max_body_size 8m;";
const SHOP_AFTER = "    client_max_body_size 20m;";
export const shopConf = (changed: boolean) =>
    `server {\n    listen 443 ssl;\n    server_name shop.example.com;\n    ssl_certificate /etc/nginx/ssl/shop.pem;\n    ssl_certificate_key /etc/nginx/ssl/shop.key;\n${changed ? SHOP_AFTER : SHOP_BEFORE}\n    location / {\n        proxy_pass http://127.0.0.1:3000;\n        proxy_set_header Host $host;\n    }\n}\n`;

const pulled = (services: string[]) => [`[+] Pulling ${services.length}/${services.length}`, ...services.map((s) => ` \x1b[32m✔\x1b[0m ${s} Pulled`), ""].join("\n");
const started = (services: string[]) => [`[+] Running ${services.length}/${services.length}`, ...services.map((s, i) => ` \x1b[32m✔\x1b[0m Container ${s}  \x1b[32mStarted\x1b[0m  ${(1.1 + i * 0.7).toFixed(1)}s`), ""].join("\n");

const deploy = (host: string, at: number, folder: string, services: string[], health: [string, string]) =>
    visit(host, BEN, at, "platypus", [
        [5, `cd ${folder}`],
        [4, "grep image compose.yaml", services.map((s) => `    image: registry.example.com/shop/${s}:${OLD_VERSION}\n`).join("")],
        [14, `sed -i 's/${OLD_VERSION}/${NEW_VERSION}/' compose.yaml`],
        [6, "docker compose pull -q && docker compose up -d", pulled(services) + started(services)],
        [31, "docker compose ps --format 'table {{.Name}}\\t{{.Status}}'", `NAME      STATUS\n${services.map((s) => `${(s === "web" ? "shop" : s).padEnd(9)} Up 24 seconds\n`).join("")}`],
        [9, health[0], health[1]],
        [12, "exit"],
    ], { title: `Deploy ${NEW_VERSION} to ${host}` });

export const VISITS: Record<string, () => Visit[]> = {
    "web-01": () => [
        deploy("web-01", DEPLOYED, "/srv/shop", ["web"], ["curl -s http://127.0.0.1:3000/version", `{"version":"${NEW_VERSION}"}\n`]),
        visit("web-01", BEN, NGINX_CHANGED - 74, "platypus", [
            [7, "tail -n 3 /var/log/nginx/error.log", '[error] 1284#1284: *90211 client intended to send too large body: 11534336 bytes, client: 203.0.113.41, server: shop.example.com, request: "POST /api/photos HTTP/1.1"\n[error] 1284#1284: *90764 client intended to send too large body: 9437184 bytes, client: 203.0.113.17, server: shop.example.com, request: "POST /api/photos HTTP/1.1"\n[error] 1284#1284: *91150 client intended to send too large body: 12582912 bytes, client: 203.0.113.41, server: shop.example.com, request: "POST /api/photos HTTP/1.1"\n'],
            [21, "cd /etc/nginx/conf.d && cp shop.conf /tmp/shop.conf"],
            [12, "grep -n body_size shop.conf", `6:${SHOP_BEFORE}\n`],
            [32, "sed -i 's/body_size 8m/body_size 20m/' shop.conf"],
            [5, "diff /tmp/shop.conf shop.conf", `6c6\n< ${SHOP_BEFORE}\n---\n> ${SHOP_AFTER}\n`],
            [9, "nginx -t", "nginx: the configuration file /etc/nginx/nginx.conf syntax is ok\nnginx: configuration file /etc/nginx/nginx.conf test is successful\n"],
            [6, "systemctl reload nginx"],
            [8, "curl -sI https://shop.example.com/ | head -n 1", "HTTP/1.1 200 OK\n"],
            [7, "exit"],
        ], { title: "Larger photos for the shop" }),
    ],
    "api-01": () => [deploy("api-01", DEPLOYED_API, "/srv/api", ["orders", "stock", "worker"], ["curl -s http://127.0.0.1:8080/health", '{"status":"ok"}\n'])],
    "mail-01": () => [
        visit("mail-01", ADA, PASSWORDS_ALLOWED - 41, "platypus", [
            [11, "grep -n PasswordAuthentication /etc/ssh/sshd_config", "3:PasswordAuthentication no\n"],
            [28, "sed -i '3s/no/yes/' /etc/ssh/sshd_config"],
            [6, "sshd -t && systemctl reload sshd"],
            [44, "journalctl -u sshd -n 1", "sshd[1187]: Accepted password for ada from 198.51.100.77 port 50412 ssh2\n"],
            [9, "exit"],
        ]),
        visit("mail-01", ADA, PASSWORDS_ALLOWED + 22, "ssh", [[4, "ls Maildir"]], { password: true }),
    ],
    "db-02": () => [
        visit("db-02", ADA, office.workday(17, "09:06:51"), "platypus", [
            [8, "cat /proc/mdstat", "Personalities : [raid1]\nmd0 : active raid1 nvme0n1p2[0]\n      488253440 blocks super 1.2 [2/1] [U_]\n      bitmap: 3/4 pages [12KB], 65536KB chunk\n\nunused devices: <none>\n"],
            [19, "mdadm --detail /dev/md0 | grep -E 'State|Devices'", "      Raid Devices : 2\n     Total Devices : 1\n             State : clean, degraded\n    Active Devices : 1\n"],
            [35, "echo 'New disk ordered, comes in about four weeks' >> /root/notes.txt"],
            [6, "exit"],
        ]),
    ],
    "files-01": () => [
        visit("files-01", ADA, office.workday(1, "16:48:22"), "platypus", [
            [6, "systemctl list-timers backup.timer --no-pager", "NEXT                 UNIT          ACTIVATES\nevery day 02:30 UTC  backup.timer  backup.service\n"],
            [16, "ls /srv/backup/nightly | tail -n 1", `${nightlyFile(office.workday(1, "16:48:22"))}\n`],
            [13, "ls /srv/backup", "README.txt  nightly  old\n"],
            [21, "exit"],
        ]),
    ],
    "win-office": () => [
        visit("win-office", ADA, office.workday(9, "11:19:37"), "platypus", [
            [9, "Get-SmbServerConfiguration", "\nEnableSMB1Protocol EnableSMB2Protocol RequireSecuritySignature\n------------------ ------------------ ------------------------\nTrue               True               False\n\n"],
            [41, "Get-Service BookkeepingServer", "\nStatus  Name              DisplayName\n------  ----              -----------\nRunning BookkeepingServer Bookkeeping Server\n\n"],
            [17, "Get-Content C:\\Accounting\\Scans\\README.txt", "The scanner puts its files here over SMBv1. Move them to Invoices once they are booked.\n"],
            [22, "exit"],
        ], { title: "Who still needs SMBv1?" }),
    ],
    "mac-design": () => [
        visit("mac-design", ADA, office.workday(5, "16:03:52"), "platypus", [
            [6, "sw_vers -productVersion", "26.7.3\n"],
            [18, "brew outdated", "ffmpeg (8.1.2) < 8.1.3\ngettext (0.26) < 1.0\nglib (2.86.2) < 2.86.3\nimagemagick (7.1.2-33) < 7.1.2-35\njpeg-turbo (3.1.2) < 3.1.3\nlibpng (1.6.58) < 1.6.59\nxz (5.8.1) < 5.8.2\n"],
            [27, "du -sh /Users/emil/Pictures", " 87G\t/Users/emil/Pictures\n"],
            [11, "exit"],
        ]),
    ],
    "ci-01": () => [
        visit("ci-01", BEN, CI_LOST - 561, "platypus", [
            [9, "systemctl is-active ci-runner", "active\n"],
            [14, "tail -n 2 /home/deploy/builds/last.log", "build 4710: ok\nbuild 4711: ok\n"],
            [103, "free -m", "               total        used        free      shared  buff/cache   available\nMem:           15892        4127         913          64       10852       11401\nSwap:              0           0           0\n"],
        ], { broken: "agent disconnected" }),
    ],
};

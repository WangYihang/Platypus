// What ada and ben did in the terminal, command by command.

import { nightlyFile } from "../../world/parts/backup";
import { shopVisits } from "../../world/parts/online_shop";
import { RAID_SEEN } from "../../world/parts/postgres";
import { type Visit, visit } from "../../world/visits";
import { CI_LOST, PASSWORDS_ALLOWED, office } from "./events";
import { SHOP } from "./online_shop";
import { ADA, BEN } from "./people";

export const VISITS: Record<string, () => Visit[]> = {
    ...shopVisits(SHOP),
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
            [8, "cat /proc/mdstat", RAID_SEEN.status],
            [19, "mdadm --detail /dev/md0 | grep -E 'State|Devices'", RAID_SEEN.detail],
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

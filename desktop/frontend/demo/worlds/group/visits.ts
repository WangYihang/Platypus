// What 陈思远 and 李文静 did in the terminal, command by command.

import { nightlyFile } from "../../world/parts/backup";
import { shopVisits } from "../../world/parts/online_shop";
import { RAID_SEEN } from "../../world/parts/postgres";
import { type Visit, visit } from "../../world/visits";
import { LINE_LOST, PASSWORDS_ALLOWED, office } from "./events";
import { MALL } from "./online_shop";
import { CHEN, LI } from "./people";

type Visits = Record<string, () => Visit[]>;

export const CENTRE_VISITS: Visits = {
    "jump-01": () => [
        visit("jump-01", CHEN, PASSWORDS_ALLOWED - 41, "platypus", [
            [11, "grep -n PasswordAuthentication /etc/ssh/sshd_config", "3:PasswordAuthentication no\n"],
            [28, "sed -i '3s/no/yes/' /etc/ssh/sshd_config"],
            [6, "sshd -t && systemctl reload ssh"],
            [44, "journalctl -u ssh -n 1", "sshd[1187]: Accepted password for chensy from 10.10.2.15 port 50412 ssh2\n"],
            [9, "exit"],
        ], { title: "供应商远程维护，临时开放密码登录" }),
        visit("jump-01", CHEN, PASSWORDS_ALLOWED + 22, "ssh", [[4, "who"]], { password: true }),
    ],
    "fin-db-01": () => [
        visit("fin-db-01", CHEN, office.workday(14, "09:12:33"), "platypus", [
            [8, "cat /proc/mdstat", RAID_SEEN.status],
            [19, "mdadm --detail /dev/md0 | grep -E 'State|Devices'", RAID_SEEN.detail],
            [35, "echo '备用磁盘已申请采购，预计四周到货' >> /root/notes.txt"],
            [6, "exit"],
        ], { title: "检查磁盘阵列" }),
    ],
    "oa-01": () => [
        visit("oa-01", LI, office.workday(3, "17:48:20"), "platypus", [
            [7, "systemctl is-active oa nginx redis", "active\nactive\nactive\n"],
            [15, "df -h /data | tail -n 1", "/dev/vdb1      1000G  402G  599G  41% /data\n"],
            [12, "exit"],
        ]),
    ],
};

export const PLANT_VISITS: Visits = {
    "files-01": () => [
        visit("files-01", CHEN, office.workday(1, "16:35:49"), "platypus", [
            [6, "systemctl list-timers backup.timer --no-pager", "NEXT                 UNIT          ACTIVATES\nevery day 02:30 CST  backup.timer  backup.service\n"],
            [16, "ls /srv/backup/nightly | tail -n 1", `${nightlyFile(office.workday(1, "16:35:49"))}\n`],
            [13, "ls /srv/backup", "README.txt  nightly  old\n"],
            [21, "exit"],
        ]),
    ],
    "qc-01": () => [
        visit("qc-01", CHEN, office.workday(8, "10:22:05"), "platypus", [
            [9, "Get-SmbServerConfiguration", "\nEnableSMB1Protocol EnableSMB2Protocol RequireSecuritySignature\n------------------ ------------------ ------------------------\nTrue               True               False\n\n"],
            [38, "Get-Content C:\\QC\\说明.txt", "三坐标测量机通过 SMBv1 将报告写入 Reports。\n"],
            [22, "exit"],
        ], { title: "确认 SMBv1 的使用情况" }),
    ],
    "gw-xc": () => [
        visit("gw-xc", LI, LINE_LOST - 412, "platypus", [
            [9, "systemctl is-active line-relay", "active\n"],
            [21, "ls /var/lib/relay | wc -l", "0\n"],
        ], { broken: "agent disconnected" }),
    ],
};

export const COMMERCE_VISITS: Visits = {
    ...shopVisits(MALL),
    "mac-design": () => [
        visit("mac-design", CHEN, office.workday(6, "11:04:17"), "platypus", [
            [6, "sw_vers -productVersion", "26.7.3\n"],
            [27, "du -sh /Users/linnan/Pictures", " 87G\t/Users/linnan/Pictures\n"],
            [11, "exit"],
        ]),
    ],
};

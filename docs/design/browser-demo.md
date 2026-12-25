# The demo in the browser: its world

The data of the demo on the website ([#666](https://github.com/WangYihang/Platypus/issues/666)). **Status:** both worlds are built, the shop and the [Chinese one](#the-chinese-world). It shows v2.1.0. The [website](website.md#the-demo-in-the-browser) has it at `/demo/`. How the demo is built is in `desktop/frontend/demo/README.md`.

One rule: everything follows from the hosts, people and events below. A deployment is in the command history, the changed files, the timeline, the logins and the recording, because all of them read the same event.

## The company

An online shop for bicycle parts, without a name: its domain is `example.com`. About twenty people work in an office with a warehouse in Amsterdam. The shop runs at a hosting company in Frankfurt, with a proxy in Singapore. A pickup point in São Paulo has one small computer behind a home router.

| Person | Role in the project | What they do |
|---|---|---|
| ada | Admin, also of the server; the visitor is signed in as ada | Runs the hosts |
| ben | Operator | Develops the shop, deploys it |
| chloe | Viewer | Runs the warehouse, looks at the file server |

The visitor is an admin so that every page can be opened. What would need a server, such as adding a member, says that it is not part of the demo.

## The hosts

| Host | System | Place | What it does |
|---|---|---|---|
| web-01, web-02 | Ubuntu 24.04 | Frankfurt | nginx and the shop, in containers |
| api-01 | Ubuntu 24.04 | Frankfurt | Orders, stock and a worker, in containers |
| db-01 | Debian 12 | Frankfurt | PostgreSQL, with db-02 as its replica |
| metrics-01 | Ubuntu 24.04 | Frankfurt | Prometheus |
| db-02 | Debian 12, a physical server | Amsterdam | Replica of db-01, on a RAID 1 |
| files-01 | Debian 12 | Amsterdam | Shared files and their backup |
| mail-01 | Rocky Linux 9 | Amsterdam | Mail |
| ci-01 | Ubuntu 24.04 | Amsterdam | Builds; offline for three hours |
| edge-01 | Debian 12, arm64 | Singapore | Proxy in front of the shop |
| pi-store | Debian 12, arm64 | São Paulo | Label printer of the pickup point, behind NAT |
| win-office | Windows Server 2022 | Amsterdam | Accounting |
| mac-design | macOS | Amsterdam | Product pictures |

web-old is archived: web-01 and web-02 replaced it. Windows and macOS have the pages that the product has for them, and each opens its own shell: PowerShell and zsh. On win-office the scan finds SMBv1, which an old scanner still needs; `Set-SmbServerConfiguration -EnableSMB1Protocol $false` closes the finding.

## What happened

Times are counted from the moment the page is opened, so the demo does not age. Weekdays and hours are those of each place.

| When | Event |
|---|---|
| 21 months ago | Before a migration, ada copies the shared files to `/srv/backup/old` on files-01. Nobody deletes the copy |
| 26 days ago | A disk of the RAID in db-02 fails |
| 6 working days ago | ben deploys version 2.14.0 to web-01 and api-01. web-02 was being restarted and stays at 2.13.2 |
| 4 working days ago | ada allows passwords for SSH on mail-01, for a phone that cannot use a key, and forgets it |
| 2 working days ago | ben changes the nginx configuration on web-01, in a recorded terminal session |
| Last two nights | An address tries passwords on mail-01, some 1,400 times. None is right |
| Last night, 02:30 | The backup on files-01 fails: the disk is full |
| 3 hours ago | ci-01 loses its connection |

## While the page is open

| What | How often |
|---|---|
| CPU, memory and load of each process and host | At any moment another value; a record each minute, as in the product. The curves, the process list, `top`, `free` and `uptime` read the same function |
| Latency, last seen | Every 20 seconds |
| Lines of nginx, HAProxy, PostgreSQL, mail, cron and the containers | At the pace of each, more while the host is busy; none from a service that is stopped |
| A colleague comes, by SSH or to the pages of Platypus | About every 12 minutes while the office works, else every 35 |
| A password is tried on a host that everybody reaches | About once an hour on each |

All of it follows from the time and a fixed seed: whoever asks gets what has happened since the last time. A hidden page asks nothing. None of it raises an alert.

## The stories

Each starts on the overview, can be found without help, and changes the pages when the visitor acts.

1. **The full disk.** Alert → usage → disk space or `du` → delete the old copy. The use falls from 99% to 69%, and the alert ends.
2. **The failed backup.** Problem → service and its log ("No space left on device") → story 1 → start `backup.service` again. It succeeds, a new file is there and the problem is gone.
3. **The failed logins.** Alert → logins of mail-01 → SSH check, which names the setting → change it in the file and reload `ssh`. The finding is gone at once.
4. **The old version.** Two hosts show different pages of the shop. The command `curl -s http://127.0.0.1:3000/version` on both at once prints the version of each: web-02 has the old one. A command on all hosts reports ci-01 as offline. In the folder of the shop on web-02, a new version in `compose.yaml` and `docker compose up -d` finish the release.
5. **The missing disk.** Problem on db-02 → hardware shows the RAID with one of two disks. The visitor acknowledges the alert and leaves a note and a tag.

The line at the top offers the first story that is not solved yet, then the next one (`stories` of a world, `world/parts/stories.ts`). The missing disk is not among them: nobody can put in a disk here.

## Highlights

Taken from the first page and the features page of the website and from the navigation of the web UI. "Story" is one of the five above.

| Highlight | Where | Host and event |
|---|---|---|
| Overview | Overview | All |
| Map, globe, topology | Hosts | Four places; pi-store behind NAT |
| The network in the past | Hosts, Topology | Last night at 03:12 (before 04:00 at another time of the last 24 hours, so that it can always be seen) files-01, a way for three hosts, was lost for half an hour; two of them found db-02 (`relayed` of a project) |
| Tags and notes | Hosts, a host's header | Story 5 |
| Terminal | Every host | Stories 1 to 3 |
| Recording and playback | Activity, Recordings | ben changes nginx on web-01 |
| Files: preview, editing, upload | Files | files-01, the nginx files of web-01 |
| Transfers | Activity, Transfers | What the visitor uploads and downloads |
| Resource usage | Usage | Shop hours on web-01; nightly peaks on db-01 |
| Processes, services, logs, network | Host pages | All |
| Disk space | Disk space | Story 1 |
| Containers, their logs, start and stop | Containers | web-01, web-02, api-01 |
| Web servers | Host page, System | web-01, web-02: a mistake in the file of nginx shows in the report and in `nginx -t`, and keeps nginx from starting |
| Databases | Host page, System | db-01 and its replica db-02 |
| Known vulnerabilities | Inventory, Vulnerabilities; a host's page | db-02, files-01 and mail-01 have some with a repair |
| Install updates | Hosts, Activity, Tasks | db-02, files-01, mail-01 |
| Scripts and schedules | Activity, Scripts | Disk space each day; the version of the shop by hand, which shows story 4 |
| Muting alerts | Alerts, Mutes | One planned for the hosts of the office, one that ended early |
| Problems | Inventory, Problems | Stories 2 and 5 |
| Backups | Inventory, Backups | files-01 failed, db-01 good |
| Hardware | Hardware | db-02 |
| Alerts | Alerts | Stories 1 to 3 and 5; ci-01 offline |
| Alert rules and channels | Alerts | Rules can be turned off; only the channel in the web UI, as nothing is sent |
| Bulk task | Hosts, Activity, Tasks | Story 4 |
| Compare two hosts | Inventory, Compare | web-01 and web-02 |
| Logins | Logins | Story 3 |
| SSH check | SSH | Story 3 |
| Security scan, passwords in files | Findings, Credential files | A password in the compose file of api-01 |
| Reachable ports, certificates | Network security | A certificate on edge-01 that ends in 12 days |
| Changed files | File integrity, File changes | `nginx.conf` on web-01, `sshd_config` on mail-01 |
| Timeline | Timeline | web-01: the deployment and the change of nginx |
| Command history | History, Inventory search | The deployments of ben |
| Updates | Updates & trust | db-02 has 57 security updates waiting; `apt upgrade` in the terminal installs them |
| Packages, users, tasks, autostart, environment | Host pages | All Linux hosts |
| Git repositories, developer tools | Host pages | ci-01, web-01 |
| Inspections | Security, Inspections | A weekly check of all hosts |
| Machines without an agent | Inventory, Machines | Printers in the office and the warehouse |
| Report on a host | Report, Reports | Two that ben made, on web-01 and files-01; the visitor can make more. The PDF is one real file for each language, of files-01 on the day it was made; other hosts say that it is not part of the demo |
| Backup of the server | Admin, Server status | Its state; to start one is not part of the demo |
| Port forwarding | Port forwarding | PostgreSQL on db-01; shown, not connected |
| Members and roles | Settings, Admin | ada, ben, chloe |
| Activity log | Activity, Events | All of the above |
| Plugins | Marketplace, a host's plugins | The built-in ones on each host; an index of the shop with two of its own |
| AI client | AI agents | The page to connect one; shown, not connected |
| Adding a host | Hosts, Enrollment | A command for edge-02 that waits; a new one can be made, nothing answers at its address |

## What makes it believable

- **Numbers agree.** `df`, `du`, the pages and the alerts are computed from the same files.
- **Usage follows work.** Hours of a shop or an office, weekends, bursts, a job every hour, a backup at night. There is no peak in the night in which the backup failed.
- **Versions belong together.** The packages, their versions and the updates that wait are from the lists of the distributions.
- **Vulnerabilities** are the real ones of these versions, as Debian, Ubuntu and Rocky Linux publish them. The day of the data is fixed. There is none for openEuler, Anolis OS, OpenCloudOS and Windows, and the page says so. Hosts that install updates themselves have none with a repair.
- **The kernel** is held back by every update: the demo cannot restart a host.
- **Processes** have the roles, the load and the numbers of real ones: the workers of nginx do the work, and what started later has a higher number.
- **News.** The hosts tell something new every five seconds, by the event `hosts.changed` of the product. A real server sends it less often.
- **Addresses** are from the ranges for documentation, names from `example.com`.
- **Files** that a visitor is likely to open have readable content.
- **Size.** The data of a page is loaded with that page.

## The Chinese world

English opens the shop, Chinese opens this group. The engine is the same; a world is only data: company, projects, people, hosts, events, and the texts in files and logs. The language at opening chooses the world. Changing it later starts the demo again in the other one, after a notice.

### The company

衡栎集团, invented: a group of about 1,200 people that makes pumps and valves. Head office in 合肥, production in 芜湖 with a second site in 宣城, cloud hosts in 上海. The text says nothing of its owners, customers or certificates, so that a state-owned firm and a private one can both recognise themselves. A web search found no firm of this name; the register of companies was not searched. Domains are under `example.com`, as `example.cn` is not reserved.

| Person | Account | Role | What they do |
|---|---|---|---|
| 陈思远 | chensy | Admin; the visitor | 信息中心，系统管理 |
| 李文静 | liwj | Operator | 信息中心，运维与发布 |
| 赵立新 | zhaolx | Operator in 生产基地 only | 车间信息化 |
| 周敏 | zhoum | Viewer | 内部审计，只读 |

Time is Asia/Shanghai. Offices work from Monday to Friday, the workshop in two shifts from Monday to Saturday, the online shop is busiest in the evening. 元旦, 春节, 端午节, 中秋节 (the last three from the calendar of the browser), 劳动节 and 国庆节 are holidays; 清明节 and the days moved by the yearly notice are not known to the demo. The clocks of the hosts show CST.

### Three projects

| Project | Host | System | What it does |
|---|---|---|---|
| 集团信息中心 | oa-01 | openEuler 24.03 | 办公系统 |
| | fin-app-01 | openEuler 24.03 | 财务系统 |
| | fin-db-01 | openEuler 24.03, a physical server | 财务数据库, PostgreSQL on a RAID 1 |
| | backup-01 | Rocky Linux 9 | 备份服务器 |
| | jump-01 | Debian 12 | 运维跳板机, reachable from outside |
| | ad-01 | Windows Server 2022 | 域控与 DNS |
| 生产基地 | mes-01 | Anolis OS 8 | 生产管理系统 |
| | files-01 | Anolis OS 8 | 图纸与工艺文件 |
| | line-01, line-02 | Windows Server 2022 | 一号线、二号线采集服务器 |
| | qc-01 | Windows Server 2022 | 质检数据采集服务器 |
| | gw-xc | Debian 12, arm64 | 宣城厂区, behind NAT; offline for three hours |
| 电商业务 | web-01, web-02 | OpenCloudOS 9 | 商城, in Docker containers |
| | api-01 | Ubuntu 24.04 | 订单与库存, in containers |
| | db-01 | Debian 12 | PostgreSQL |
| | edge-01 | Debian 12 | 入口代理 |
| | mac-design | macOS | 商品图片 |

Known vulnerabilities and updates to install are on backup-01. The report of databases is on db-01 only: whether it gets into PostgreSQL as openEuler installs it was not tested. The report of web servers is on web-01 and web-02. The scripts check the disks each day and the version of the shop by hand; a planned mute is for the lines of 生产基地.

OpenCloudOS publishes no advisories, so the page of updates says for it, as the product does, that it is not known which updates close a hole. edge-01 was planned with Alpine, which would have left several pages empty. No Podman on these hosts. Of Windows only Server 2022 is tested; the system of the three hosts of the workshop stands in one place (`WORKSHOP` in `worlds/group/hosts.ts`), to be changed when Windows 10 and 11 are.

### The stories

| Project | Story | Shared with the shop |
|---|---|---|
| 生产基地 | **图纸服务器磁盘将满，夜间备份失败。** files-01 keeps a copy of the drawings from before a migration. Deleting it ends the alert; then the backup succeeds. | 1 and 2 |
| 集团信息中心 | **跳板机遭口令猜测。** Password logins were opened on jump-01 for a supplier's visit and not closed again. The SSH check names the line. | 3 |
| 电商业务 | **新版本只发布了一半。** web-02 was restarting and has the old version. | 4 |
| 集团信息中心 | **财务数据库缺一块磁盘。** fin-db-01 runs on one of two disks; the new one is ordered. | 5 |
| 生产基地 | **二号线没有数据。** New. Last night line-02 installed updates and started again; its collection service did not. The note of 赵立新 on the host says since when the data is missing. Services → start it → its log shows data again. The security check of the same host finds the password of the automatic logon in clear text. | – |

李文静 deploys and changes nginx in recorded sessions, as ben does. Notes, READMEs, comments in configuration files and names of alert rules are Chinese; commands, file names and the logs of programs are English. Windows shows its own texts in Chinese, as a Chinese Windows does.

### Decided

1. The name is 衡栎集团. It stands in `worlds/group/name.ts` only, so that it can be changed.
2. Addresses: `10.x` for the two inner projects, documentation ranges for the cloud and everything public.

// A Mac: the jobs of launchd, folders, packages of Homebrew and log lines that each has.

import type { Talk } from "../contract";
import { world } from "../current";
import type { Host, System } from "../host";
import { plant, withMeta } from "../spec";
import { DAY, GB, HOUR, KB, MB, MINUTE } from "../time";
import { KINDS } from "./kinds";

export const MACOS: System = { os: "darwin", platform: "darwin", family: "Standalone Workstation", version: "26.7.3", name: "macOS 26.7.3", kernel: "25.6.0", arch: "arm64" };

type Row = [label: string, command: string, megabytes: number, user?: string, port?: number];

/** The jobs that run; those without a process follow. */
const JOBS: Row[] = [
    ["com.apple.WindowServer", "/System/Library/PrivateFrameworks/SkyLight.framework/Resources/WindowServer -daemon", 212, "_windowserver"], ["com.apple.airportd", "/usr/libexec/airportd", 19], ["com.apple.apsd", "/System/Library/PrivateFrameworks/ApplePushService.framework/apsd", 14],
    ["com.apple.audio.coreaudiod", "/usr/sbin/coreaudiod", 22, "_coreaudiod"], ["com.apple.backupd", "/System/Library/CoreServices/backupd.bundle/Contents/Resources/backupd", 17], ["com.apple.bluetoothd", "/usr/sbin/bluetoothd", 18],
    ["com.apple.cfprefsd.xpc.daemon", "/usr/sbin/cfprefsd daemon", 9], ["com.apple.configd", "/usr/libexec/configd", 12], ["com.apple.coreservicesd", "/System/Library/CoreServices/coreservicesd", 8], ["com.apple.diskarbitrationd", "/usr/libexec/diskarbitrationd", 6],
    ["com.apple.distnoted.xpc.daemon", "/usr/sbin/distnoted daemon", 7], ["com.apple.fseventsd", "/System/Library/Frameworks/CoreServices.framework/Versions/A/Frameworks/FSEvents.framework/Versions/A/Support/fseventsd", 11], ["com.apple.locationd", "/usr/libexec/locationd", 16, "_locationd"],
    ["com.apple.logd", "/usr/libexec/logd", 29], ["com.apple.loginwindow", "/System/Library/CoreServices/loginwindow.app/Contents/MacOS/loginwindow", 41], ["com.apple.mDNSResponder.reloaded", "/usr/sbin/mDNSResponder", 13, "_mdnsresponder"], ["com.apple.metadata.mds", "/System/Library/Frameworks/CoreServices.framework/Frameworks/Metadata.framework/Support/mds", 118],
    ["com.apple.notifyd", "/usr/sbin/notifyd", 6], ["com.apple.opendirectoryd", "/usr/libexec/opendirectoryd", 21], ["com.apple.powerd", "/System/Library/CoreServices/powerd.bundle/powerd", 8], ["com.apple.screensharing", "/System/Library/CoreServices/RemoteManagement/screensharingd.bundle/Contents/MacOS/screensharingd", 15, "root", 5900],
    ["com.apple.securityd", "/usr/sbin/securityd -i", 12], ["com.apple.smbd", "/usr/sbin/smbd", 9, "root", 445], ["com.apple.softwareupdated", "/System/Library/PrivateFrameworks/SoftwareUpdate.framework/Resources/softwareupdated", 27], ["com.apple.syslogd", "/usr/sbin/syslogd", 5], ["com.apple.syspolicyd", "/usr/libexec/syspolicyd", 33],
    ["com.apple.tccd.system", "/System/Library/PrivateFrameworks/TCC.framework/Support/tccd system", 13], ["com.apple.thermalmonitord", "/usr/libexec/thermalmonitord", 9], ["com.apple.timed", "/usr/libexec/timed", 7, "_timed"], ["com.apple.trustd", "/usr/libexec/trustd --runMode system", 12, "_trustd"], ["com.apple.UserEventAgent-System", "/usr/libexec/UserEventAgent System", 15],
    ["com.openssh.sshd", "", 0],
];
const WAITING = [
    "com.apple.AssetCache.builtin", "com.apple.auditd", "com.apple.bootpd", "com.apple.CrashReporterSupportHelper", "com.apple.cvmsServ", "com.apple.dhcp6d", "com.apple.ftp-proxy", "com.apple.InstallerDiagnostics.installerdiagd", "com.apple.kcproxy", "com.apple.mdmclient.daemon", "com.apple.mobile.storage_mounter", "com.apple.newsyslog",
    "com.apple.periodic-daily", "com.apple.periodic-monthly", "com.apple.periodic-weekly", "com.apple.postfix.master", "com.apple.rpcbind", "com.apple.sysdiagnose", "com.apple.systemstats.daily", "com.apple.uninstalld", "com.apple.webinspectord", "org.cups.cupsd",
];
const CPU: Record<string, number> = { "com.apple.WindowServer": 4.2, "com.apple.metadata.mds": 1.6, "com.apple.logd": 0.5 };

export function services(h: Host) {
    const { user, agent } = KINDS.darwin;
    const root = (pid: number, name: string, command: string, megabytes: number) => ({ pid, ppid: pid === 1 ? 0 : 1, name, command, user, cpu: 0.2, memory: megabytes * MB, threads: 11, started: h.facts.bootedAt + (pid === 1 ? 0 : 21) });
    h.roots.push(root(1, "launchd", "/sbin/launchd", 24), root(h.newPid(h.facts.bootedAt), agent, `${KINDS.darwin.home(user)}/.platypus/agent/${agent}`, 38));
    for (const [name, command, megabytes, owner = user, port] of JOBS) {
        h.add({ name, description: "", ...(command ? { program: { command, user: owner, cpu: CPU[name] ?? 0.06, memory: megabytes * MB, threads: 3 + (name.length % 7) } } : { state: "inactive" as const }), ...(port && { ports: [{ port }] }) });
    }
    for (const name of WAITING) h.add({ name, description: "", state: "inactive" });
}

const pickOf = <T>(list: T[], n: number) => list[Math.floor(n * list.length)]!;

/** What the system writes into its log; much of it says little, as there. */
export const TALKS: Talk[] = [
    { by: "com.apple.timed", source: "timed", every: 47 * MINUTE, steady: true, say: ({ pick }) => `cmd,settimeofday,adjustment,${(pick(1) * 0.02 - 0.01).toFixed(6)}` },
    { by: "com.apple.mDNSResponder.reloaded", source: "mDNSResponder", every: 6 * MINUTE, say: ({ pick, host }) => `[R${1000 + Math.floor(pick(1) * 8000)}] getaddrinfo stop -- hostname: ${pickOf(["files-01", "shop", "time"], pick(2))}.example.com, client pid: ${host.agentPid}` },
    { by: "com.apple.powerd", source: "powerd", every: 3 * HOUR, steady: true, say: ({ pick }) => `Process coreaudiod.${200 + Math.floor(pick(1) * 90)} Released PreventUserIdleSystemSleep "com.apple.audio.context.preventuseridlesleep"` },
    { by: "com.apple.softwareupdated", source: "softwareupdated", every: 11 * HOUR, steady: true, say: () => "SUOSUScanController: Scan for updates finished, 1 updates found" },
    { by: "com.apple.backupd", source: "backupd", every: HOUR, after: 23 * MINUTE + 41, steady: true, say: ({ pick }) => `Completed backup in ${41 + Math.floor(pick(1) * 90)} seconds` },
    { by: "com.apple.syspolicyd", source: "syspolicyd", every: 5 * HOUR, steady: true, priority: 3, say: () => "Unable to initialize qtn_proc: 3" },
    { by: "com.apple.metadata.mds", source: "mds", every: 40 * MINUTE, say: ({ pick }) => `(Normal) Volume: volume:0x${Math.floor(pick(1) * 2 ** 28).toString(16)} ********** Finished indexing of ${3 + Math.floor(pick(2) * 60)} items` },
];

export function files(h: Host) {
    const { account } = world.visitor;
    plant(h.files, "/", {
        Applications: { "Safari.app": 14 * MB, Utilities: { "Terminal.app": 9.3 * MB, "Disk Utility.app": 6.1 * MB, "Activity Monitor.app": 9.8 * MB } },
        Library: { "Application Support": { Apple: { "assets.car": 1.9 * GB } }, Fonts: { "Arial Unicode.ttf": 23 * MB }, LaunchDaemons: {}, LaunchAgents: {}, Logs: { "install.log": withMeta({ days: 9 }, 11 * MB) }, Preferences: { "com.apple.SoftwareUpdate.plist": 0.6 * KB } },
        System: { Library: { CoreServices: { "SystemVersion.plist": plist(h) }, Frameworks: { "frameworks.dyld": 6.4 * GB } }, Volumes: {} },
        Users: { Shared: {}, [account]: withMeta({ owner: account, days: 11 }, { Desktop: {}, Documents: {}, Downloads: {}, Library: { Caches: { "com.apple.Safari": 214 * MB } }, ".zprofile": 'eval "$(/opt/homebrew/bin/brew shellenv)"\n' }) },
        Volumes: {}, bin: { bash: 1.3 * MB, ls: 0.15 * MB, zsh: 1.4 * MB },
        etc: { hosts: "##\n# Host Database\n#\n# localhost is used to configure the loopback interface\n# when the system is booting.  Do not change this entry.\n##\n127.0.0.1\tlocalhost\n255.255.255.255\tbroadcasthost\n::1             localhost\n", "pf.conf": PF, shells: "/bin/bash\n/bin/csh\n/bin/dash\n/bin/ksh\n/bin/sh\n/bin/tcsh\n/bin/zsh\n", zshrc: "# System-wide profile for interactive zsh(1) shells.\n" },
        opt: { homebrew: { bin: {}, Cellar: Object.fromEntries(BREW.map(([name, version]) => [name, { [version]: { [name]: (4 + name.length * 3) * MB } }])) } },
        private: { var: { vm: withMeta({ days: 0 }, { sleepimage: 2 * GB }), db: { "uuidtext.db": 0.7 * GB } } }, tmp: {},
        usr: { bin: { curl: 0.7 * MB, git: 0.12 * MB, python3: 0.12 * MB }, lib: { "libobjc.A.dylib": 4.6 * MB }, local: { bin: {} } },
        var: { log: { "system.log": withMeta({ days: 0 }, 1.2 * MB), "wifi.log": withMeta({ days: 0 }, 3.1 * MB) }, root: { ".platypus": withMeta({ mode: 0o700 }, { agent: { "platypus-agent": 24.6 * MB } }) } },
    });
}

const PF = 'scrub-anchor "com.apple/*"\nnat-anchor "com.apple/*"\nrdr-anchor "com.apple/*"\ndummynet-anchor "com.apple/*"\nanchor "com.apple/*"\nload anchor "com.apple" from "/etc/pf.anchors/com.apple"\n';

/** What software it says it is. */
export const BUILD = "25G342";
const plist = ({ facts: { system } }: Host) => `<?xml version="1.0" encoding="UTF-8"?>\n<plist version="1.0">\n<dict>\n\t<key>ProductBuildVersion</key>\n\t<string>${BUILD}</string>\n\t<key>ProductName</key>\n\t<string>macOS</string>\n\t<key>ProductVersion</key>\n\t<string>${system.version}</string>\n</dict>\n</plist>\n`;

/** From Homebrew: the name, the version and perhaps a newer one. */
export const BREW: [name: string, version: string, next?: string][] = [
    ["dav1d", "1.5.2"], ["exiftool", "13.44"], ["ffmpeg", "8.1.2", "8.1.3"], ["fontconfig", "2.17.1"], ["freetype", "2.14.1"], ["gettext", "0.26", "1.0"], ["ghostscript", "10.06.0"], ["giflib", "5.2.2"], ["glib", "2.86.2", "2.86.3"], ["imagemagick", "7.1.2-33", "7.1.2-35"],
    ["jpeg-turbo", "3.1.2", "3.1.3"], ["lame", "3.100"], ["libheif", "1.20.2"], ["libpng", "1.6.58", "1.6.59"], ["libraw", "0.21.4"], ["libtiff", "4.7.1"], ["libxml2", "2.15.1"], ["little-cms2", "2.17"], ["openjpeg", "2.5.4"], ["openssl@3", "3.6.0"], ["optipng", "7.9.1"], ["pngquant", "3.0.3"], ["rsync", "3.4.1"], ["webp", "1.6.0"], ["xz", "5.8.1", "5.8.2"], ["zstd", "1.5.7"],
];

const SYSTEM_USERS: [name: string, uid: number, text: string, home: string][] = [
    ["_appstore", 33, "Mac App Store Service", "/var/db/appstore"], ["_coreaudiod", 202, "Core Audio Daemon", "/var/empty"], ["_locationd", 205, "Location Daemon", "/var/db/locationd"], ["_mdnsresponder", 65, "mDNSResponder", "/var/empty"], ["_softwareupdate", 200, "Software Update Service", "/var/db/softwareupdate"],
    ["_spotlight", 89, "Spotlight", "/var/empty"], ["_timed", 266, "Time Sync Daemon", "/var/db/timed"], ["_trustd", 282, "trustd", "/var/empty"], ["_windowserver", 88, "WindowServer", "/var/empty"], ["_www", 70, "World Wide Web Server", "/Library/WebServer"], ["daemon", 1, "System Services", "/var/root"], ["nobody", 4294967294, "Unprivileged User", "/var/empty"],
];

export function users({ role }: Host) {
    const { account, fullName } = world.visitor;
    const people = [{ name: account, fullName }, ...(role.users ?? [])];
    return {
        users: [
            { username: "root", uid: 0, fullName: "System Administrator", home: "/var/root", shell: "/bin/sh", isLocked: false, groups: ["wheel"] },
            ...people.map((p, i) => ({ username: p.name, uid: 501 + i, fullName: p.fullName, home: `/Users/${p.name}`, shell: "/bin/zsh", isLocked: false, groups: i === 0 ? ["staff", "admin"] : ["staff"] })),
            ...SYSTEM_USERS.map(([username, uid, text, home]) => ({ username, uid, fullName: text, home, shell: "/usr/bin/false", isLocked: true, isSystem: true, groups: [] })),
        ],
        groups: [{ name: "admin", gid: 80, members: ["root", account] }, { name: "staff", gid: 20, members: ["root"] }, { name: "wheel", gid: 0, members: ["root"] }],
        sudoers: [{ source: "/etc/sudoers", who: "root", how: "ALL = (ALL) ALL" }, { source: "/etc/sudoers", who: "%admin", how: "ALL = (ALL) ALL" }],
    };
}

/** The apps that somebody has open. */
export function open(h: Host, name: string, megabytes: number, cpu: number, user: string) {
    const started = h.facts.bootedAt + 3 * HOUR + DAY;
    h.roots.push({ pid: h.newPid(started), ppid: 1, name, command: `/Applications/${name}.app/Contents/MacOS/${name}`, user, cpu, memory: megabytes * MB, threads: 24, started });
}

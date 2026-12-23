// What uses the space of a made-up web server (#582).

const now = () => Math.floor(Date.now() / 1000);
const MB = 1024 ** 2;
const GB = 1024 ** 3;

const root = { mountpoint: "/", device: "/dev/sda2", type: "ext4", total_bytes: 100 * GB, used_bytes: 96 * GB, inodes: 6_553_600, inodes_used: 1_104_220 };
const data = { mountpoint: "/srv/data", device: "/dev/sdb1", type: "xfs", total_bytes: 500 * GB, used_bytes: 120 * GB, inodes: 262_144_000, inodes_used: 81_300 };

const dir = (name: string, gb: number, entries: object[] = [], others = 0, othersMB = 0) => ({
    name, bytes: Math.round(gb * GB), directory: true, entries, others, others_bytes: othersMB * MB,
});
const file = (name: string, gb: number) => ({ name, bytes: Math.round(gb * GB) });

const result = (at: number, seconds: number) => ({
    searched_at_unix: at, duration_ms: seconds * 1000, file_system: root, files: 1_012_398, directories: 91_822, unreadable_directories: 2,
    agent_is_root: true, shared_blocks: false, found_bytes: 83.6 * GB, unexplained_bytes: 0.4 * GB,
    tree: dir("/", 83.6, [
        dir("var", 60.8, [
            dir("log", 43.4, [
                dir("app", 41.2, [file("debug.log", 40.9), file("access.log", 0.2)], 12, 96),
                dir("journal", 2, [{ ...dir("4f0c6c1e", 2), cut: true }]),
            ], 41, 210),
            dir("lib", 16.1, [dir("docker", 12.6, [dir("overlay2", 11.9), dir("volumes", 0.7)]), dir("mysql", 3.4)], 38, 120),
        ], 9, 1300),
        dir("home", 12.9, [dir("deploy", 12.1, [], 1204, 12_390)], 3, 820),
        dir("usr", 7.8, [dir("lib", 5.2), dir("share", 1.9)], 8, 700),
        file("swap.img", 2),
    ], 14, 102),
    largest_files: [
        { path: "/var/log/app/debug.log", bytes: 40.9 * GB }, { path: "/home/deploy/backup-2023.tar", bytes: 8.4 * GB }, { path: "/swap.img", bytes: 2 * GB },
        { path: "/var/lib/mysql/shop/orders.ibd", bytes: 1.7 * GB },
    ],
    deleted: [{ path: "/var/log/tomcat/catalina.out", bytes: 12 * GB, pid: 812, process: "java", service: "tomcat.service", processes: 1 }],
    deleted_files: 1, deleted_bytes: 12 * GB,
    known: [
        { kind: "logs", path: "/var/log", bytes: 43.4 * GB }, { kind: "containers", path: "/var/lib/docker", bytes: 12.6 * GB },
        { kind: "journal", path: "/var/log/journal", bytes: 2 * GB }, { kind: "package_cache", path: "/var/cache/apt", bytes: 0.8 * GB },
    ],
    most_entries: [{ path: "/var/spool/postfix/maildrop", entries: 412_003 }, { path: "/home/deploy/sessions", entries: 98_120 }],
});

/** The last search of / was three days ago; a new one replaces it. */
export function fakeDiskSpace() {
    let last = result(now() - 3 * 86_400, 11);
    return {
        get(params: URLSearchParams) {
            if (params.has("mountpoint")) return { host_id: "host", result: last };
            return { host_id: "host", file_systems: [{ ...root, last_search: last }, data] };
        },
        search() {
            last = result(now(), 13);
            const progress = { files: 512_000, directories: 40_100, bytes: 31 * GB, elapsed_ms: 6000 };
            return [{ progress }, { result: last }].map((l) => `${JSON.stringify(l)}\n`).join("");
        },
    };
}

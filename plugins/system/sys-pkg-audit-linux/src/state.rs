//! How old the package lists are, what is updated by itself, and whether a
//! restart is due.

use crate::item::{short, Automatic, Lists, Restart, Source};
use crate::{ini, item::Item};
use collector::page::Page;

const MAX_ENTRIES: usize = 500;

/// lists has the times at which the host refreshed its lists. The files of
/// apt and pacman have the time of the server, their directories that of the
/// refresh.
pub fn lists(src: &mut Source) {
    for (manager, dir) in [
        ("apt", "/var/lib/apt/lists/partial"),
        ("pacman", "/var/lib/pacman/sync"),
    ] {
        let st = src.stat(dir);
        if let Some(st) = src.ok(dir, st) {
            add(src, manager, "", st.mtime_unix);
        }
    }
    for (manager, dir) in [
        ("dnf", "/var/cache/dnf"),
        ("dnf", "/var/cache/libdnf5"),
        ("zypper", "/var/cache/zypp/raw"),
    ] {
        for entry in src.list(dir, MAX_ENTRIES) {
            let path = format!("{dir}/{}/repodata/repomd.xml", entry.name);
            let Some(st) = entry.stat.is_dir.then(|| src.file(&path)).flatten() else {
                continue;
            };
            let name = match manager {
                "dnf" => without_hash(&entry.name),
                _ => &entry.name,
            };
            add(src, manager, name, st.mtime_unix);
        }
    }
    let dir = "/var/cache/apk";
    let indexes = src.list(dir, MAX_ENTRIES).into_iter();
    let times = indexes.filter(|e| e.name.starts_with("APKINDEX."));
    // Which repository one belongs to is only in a hash: the oldest counts.
    if let Some(oldest) = times.map(|e| e.stat.mtime_unix).min() {
        add(src, "apk", "", oldest);
    }
}

fn add(src: &mut Source, manager: &'static str, repository: &str, refreshed_unix: i64) {
    src.push(Lists {
        manager,
        repository: short(repository),
        refreshed_unix,
    });
}

/// without_hash makes baseos of baseos-522ed8e2b2f761ff.
fn without_hash(name: &str) -> &str {
    match name.rsplit_once('-') {
        Some((repo, hash)) if hash.len() == 16 && hash.bytes().all(|b| b.is_ascii_hexdigit()) => {
            repo
        }
        _ => name,
    }
}

const TIMERS: &str = "/etc/systemd/system/timers.target.wants";
/// Those that refresh lists or update.
const TIMER_NAMES: &[&str] = &[
    "apt-daily.timer",
    "apt-daily-upgrade.timer",
    "dnf-makecache.timer",
    "dnf-automatic.timer",
    "dnf-automatic-download.timer",
    "dnf-automatic-install.timer",
    "dnf5-automatic.timer",
    "transactional-update.timer",
    "packagekit-background.timer",
];
const DNF: &str = "/etc/dnf/automatic.conf";

pub fn automatic(src: &mut Source) {
    let mut found = Vec::new();
    for entry in src.list(TIMERS, MAX_ENTRIES) {
        if TIMER_NAMES.contains(&entry.name.as_str()) {
            let path = format!("{TIMERS}/{}", entry.name);
            found.push((entry.name, "enabled".to_string(), path));
        }
    }
    for when in ["daily", "weekly", "monthly"] {
        let path = format!("/etc/cron.{when}/opensuse.org-online_update");
        if src.exists(&path) {
            found.push(("online_update".into(), when.into(), path));
        }
    }
    let text = src.file(DNF).and_then(|st| src.text(DNF, &st));
    for section in ini::parse(&text.unwrap_or_default(), true) {
        for key in [
            "upgrade_type",
            "download_updates",
            "apply_updates",
            "reboot",
        ] {
            if let Some(value) = section.get(key).filter(|_| section.name == "commands") {
                found.push((key.into(), short(value), DNF.into()));
            }
        }
    }
    for (name, value, path) in found {
        src.push(Automatic { name, value, path });
    }
}

pub fn restart(src: &mut Source, page: &Page<Item>) {
    let release = "/proc/sys/kernel/osrelease";
    let running = page.host.read_text(release);
    let running = src.ok(release, running).unwrap_or_default();
    let mut installed = Vec::new();
    for entry in src.list("/lib/modules", MAX_ENTRIES) {
        // A kernel that was removed may leave its directory.
        if src.exists(&format!("/lib/modules/{}/modules.dep", entry.name)) {
            installed.push(short(&entry.name));
        }
    }
    src.push(Restart {
        required: src.exists("/run/reboot-required"),
        running: short(&running),
        installed,
    });
}

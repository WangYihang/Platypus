//! systemd units, from their files: which are started, by what, and the
//! commands they run with their drop-ins applied.

use crate::entry::Entry;
use crate::flags;
use crate::source::Source;
use collector::accounts::Account;
use collector::host::DirEntry;
use std::collections::{BTreeMap, BTreeSet};

const MAX_DIR_ENTRIES: usize = 10_000;
const MAX_ENTRIES: usize = 2000;
const PACKAGE_DIRS: &[&str] = &["/usr/lib/systemd/", "/lib/systemd/"];
/// By precedence, as in systemd.unit(5). Both "/lib" and "/usr/lib": they
/// are one directory on most systems, then the second finds nothing new.
const SYSTEM_DIRS: &[&str] = &[
    "/run/systemd/generator.early",
    "/etc/systemd/system",
    "/run/systemd/system",
    "/run/systemd/generator",
    "/usr/local/lib/systemd/system",
    "/usr/lib/systemd/system",
    "/lib/systemd/system",
    "/run/systemd/generator.late",
];
const USER_DIRS: &[&str] = &[
    "/etc/systemd/user",
    "/run/systemd/user",
    "/usr/local/lib/systemd/user",
    "/usr/lib/systemd/user",
    "/lib/systemd/user",
];
const COMMANDS: &[&str] = &[
    "ExecCondition",
    "ExecStartPre",
    "ExecStart",
    "ExecStartPost",
    "ExecReload",
    "ExecStopPre",
    "ExecStop",
    "ExecStopPost",
];
/// Not reached by booting or logging in.
const EVENT_TARGETS: &[&str] = &[
    "ctrl-alt-del",
    "emergency",
    "exit",
    "final",
    "halt",
    "hibernate",
    "hybrid-sleep",
    "kexec",
    "poweroff",
    "reboot",
    "rescue",
    "shutdown",
    "sleep",
    "suspend",
    "suspend-then-hibernate",
    "system-update",
    "umount",
];

pub enum Manager<'a> {
    System,
    /// User units that are there for every user.
    EveryUser,
    /// What one user adds to them.
    User(&'a Account),
}

impl Manager<'_> {
    fn dirs(&self) -> Vec<String> {
        let shared = |dirs: &[&str]| dirs.iter().map(|d| d.to_string()).collect::<Vec<_>>();
        match self {
            Manager::System => shared(SYSTEM_DIRS),
            Manager::EveryUser => shared(USER_DIRS),
            Manager::User(a) => {
                let mut dirs = shared(USER_DIRS);
                dirs.insert(0, a.path(".config/systemd/user"));
                dirs.insert(3, a.path(".local/share/systemd/user"));
                dirs
            }
        }
    }

    fn owner(&self) -> Option<&Account> {
        match self {
            Manager::User(a) => Some(a),
            _ => None,
        }
    }
}

/// Files by name, in the directory that wins.
#[derive(Default)]
struct Files {
    units: BTreeMap<String, UnitFile>,
    /// By the name of the unit, or the part of it they are for.
    drop_ins: BTreeMap<String, BTreeMap<String, String>>,
    /// Links in .wants and the like: what they start, and what has them.
    links: Vec<Link>,
}

#[derive(Clone)]
struct UnitFile {
    path: String,
    link: Option<String>,
}

struct Link {
    path: String,
    unit: String,
    by: String,
}

/// What is read from a unit and its drop-ins.
#[derive(Default)]
struct Unit {
    needs: Vec<String>,
    exec: Vec<(String, String)>,
    /// "OnCalendar=daily" and the like.
    when: Vec<String>,
    user: String,
    dynamic_user: bool,
    activates: String,
    source_path: String,
    preload: bool,
}

/// A unit that something starts, or would.
struct Loaded {
    name: String,
    file: UnitFile,
    unit: Unit,
    drop_ins: Vec<String>,
}

fn suffix(name: &str) -> &str {
    name.rsplit_once('.').map_or("", |(_, s)| s)
}

fn runs_something(name: &str) -> bool {
    matches!(suffix(name), "service" | "timer" | "socket" | "path")
}

/// template_of turns "a@b.service" into "a@.service".
fn template_of(name: &str) -> Option<String> {
    let (prefix, rest) = name.split_once('@')?;
    let (instance, suffix) = rest.rsplit_once('.')?;
    (!instance.is_empty()).then(|| format!("{prefix}@.{suffix}"))
}

pub fn collect(src: &mut Source, manager: &Manager) {
    if let Manager::User(a) = manager {
        let own = [".config/systemd/user", ".local/share/systemd/user"];
        if !own.iter().any(|d| src.exists(&a.path(d))) {
            return;
        }
    }
    let files = find(src, &manager.dirs());
    let started = Started::walk(src, &files);
    report(src, manager, &files, started);
}

fn find(src: &mut Source, dirs: &[String]) -> Files {
    let mut files = Files::default();
    for dir in dirs {
        for e in src.list(dir, MAX_DIR_ENTRIES) {
            let path = format!("{dir}/{}", e.name);
            match suffix(&e.name) {
                "wants" | "requires" | "upholds" => find_links(src, &mut files, &path, &e),
                "d" => find_drop_ins(src, &mut files, &path, &e),
                "service" | "timer" | "socket" | "path" | "target" if !e.stat.is_dir => {
                    let link = src.link_target(&path, &e);
                    let file = UnitFile { path, link };
                    files.units.entry(e.name).or_insert(file);
                }
                _ => {}
            }
        }
    }
    files
}

fn find_links(src: &mut Source, files: &mut Files, dir: &str, e: &DirEntry) {
    let by = e.name.rsplit_once('.').map_or("", |(unit, _)| unit);
    for l in src.list(dir, MAX_DIR_ENTRIES) {
        files.links.push(Link {
            path: format!("{dir}/{}", l.name),
            unit: l.name,
            by: by.to_string(),
        });
    }
}

fn find_drop_ins(src: &mut Source, files: &mut Files, dir: &str, e: &DirEntry) {
    let listed = src.list(dir, MAX_DIR_ENTRIES);
    let unit = e.name.trim_end_matches(".d").to_string();
    let known = files.drop_ins.entry(unit).or_default();
    for f in listed.into_iter().filter(|f| f.name.ends_with(".conf")) {
        let path = format!("{dir}/{}", f.name);
        known.entry(f.name).or_insert(path);
    }
}

enum Found {
    Masked,
    Missing,
    Unit(String, UnitFile),
}

impl Files {
    /// resolve follows aliases to the unit's own name and file.
    fn resolve(&self, name: &str) -> Found {
        let mut name = name.to_string();
        for _ in 0..5 {
            let template = template_of(&name);
            let file = self.units.get(&name);
            let file = file.or_else(|| self.units.get(template.as_ref()?));
            let Some(file) = file else {
                return Found::Missing;
            };
            let target = file.link.as_deref().unwrap_or("");
            if target == "/dev/null" {
                return Found::Masked;
            }
            let target = crate::shell::base(target);
            let itself = target == name || template.as_deref() == Some(target);
            if target.is_empty() || itself || !self.units.contains_key(target) {
                return Found::Unit(name, file.clone());
            }
            name = target.to_string();
        }
        Found::Missing
    }

    /// drop_ins_of returns the drop-ins of a unit in the order they apply.
    fn drop_ins_of(&self, name: &str) -> Vec<String> {
        let mut names = vec![name.to_string()];
        names.extend(template_of(name));
        if let Some((stem, suffix)) = name.rsplit_once('.') {
            // "a-b-c.service" also has those in "a-b-.service.d".
            let dashes = stem.match_indices('-').map(|(i, _)| &stem[..=i]).rev();
            names.extend(dashes.map(|p| format!("{p}.{suffix}")));
            names.push(suffix.to_string());
        }
        let mut out: BTreeMap<&String, &String> = BTreeMap::new();
        for n in &names {
            for (file, path) in self.drop_ins.get(n).into_iter().flatten() {
                out.entry(file).or_insert(path);
            }
        }
        out.into_values().cloned().collect()
    }
}

fn load(src: &mut Source, files: &Files, name: String, file: UnitFile) -> Loaded {
    let mut unit = Unit::default();
    let drop_ins = files.drop_ins_of(&name);
    for path in std::iter::once(&file.path).chain(&drop_ins) {
        if let Some(st) = src.file(path) {
            if let Some(text) = src.text(path, &st) {
                unit.parse(&text);
            }
        }
    }
    Loaded {
        name,
        file,
        unit,
        drop_ins,
    }
}

impl Unit {
    fn parse(&mut self, text: &str) {
        let mut section = "";
        let mut lines = text.lines().map(str::trim);
        while let Some(first) = lines.next() {
            if first.is_empty() || first.starts_with(['#', ';']) {
                continue;
            }
            if first.starts_with('[') {
                section = first;
                continue;
            }
            let mut line = first.to_string();
            while line.ends_with('\\') {
                line.pop();
                match lines.find(|l| !l.starts_with(['#', ';'])) {
                    Some(more) => line = format!("{} {more}", line.trim_end()),
                    None => break,
                }
            }
            if let Some((key, value)) = line.split_once('=') {
                self.set(section, key.trim_end(), value.trim_start());
            }
        }
    }

    /// set applies one setting. Its value is kept only for those below:
    /// Environment and the like may hold secrets.
    fn set(&mut self, section: &str, key: &str, value: &str) {
        match (section, key) {
            ("[Unit]", "Wants" | "Requires" | "Upholds" | "BindsTo") => {
                self.needs
                    .extend(value.split_whitespace().map(String::from));
            }
            ("[Unit]", "SourcePath") => self.source_path = value.to_string(),
            ("[Timer]" | "[Path]", "Unit") | ("[Socket]", "Service") => {
                self.activates = value.to_string();
            }
            (_, k) if COMMANDS.contains(&k) => {
                reset_or_push(
                    &mut self.exec,
                    value,
                    |v| (key.to_string(), v),
                    |e| e.0 == key,
                );
            }
            ("[Service]" | "[Socket]", "User") => self.user = value.to_string(),
            ("[Service]", "DynamicUser") => {
                self.dynamic_user = matches!(value, "yes" | "true" | "1" | "on");
            }
            ("[Service]", "Environment") => {
                self.preload = !value.is_empty() && (self.preload || flags::sets_preload(value));
            }
            ("[Timer]", k) if k.starts_with("On") => self.set_when(key, value, "On"),
            ("[Socket]", k) if k.starts_with("Listen") => self.set_when(key, value, "Listen"),
            ("[Path]", k) if k.starts_with("Path") || k == "DirectoryNotEmpty" => {
                self.set_when(key, value, "");
            }
            _ => {}
        }
    }

    /// set_when: an empty value takes back all of its kind.
    fn set_when(&mut self, key: &str, value: &str, kind: &str) {
        reset_or_push(
            &mut self.when,
            value,
            |v| format!("{key}={v}"),
            |w| w.starts_with(kind),
        );
    }
}

fn reset_or_push<T>(
    list: &mut Vec<T>,
    value: &str,
    make: impl Fn(String) -> T,
    same: impl Fn(&T) -> bool,
) {
    match value.is_empty() {
        true => list.retain(|v| !same(v)),
        false => list.push(make(value.to_string())),
    }
}

/// The units that are started, with what starts them.
#[derive(Default)]
struct Started {
    units: BTreeMap<String, (Loaded, BTreeSet<String>)>,
    /// The paths of the links that start them.
    links: BTreeMap<String, Vec<String>>,
}

impl Started {
    fn walk(src: &mut Source, files: &Files) -> Self {
        let mut out = Started::default();
        let mut queue: Vec<(String, String)> = Vec::new();
        for l in &files.links {
            queue.push((l.unit.clone(), l.by.clone()));
        }
        queue.push(("default.target".into(), String::new()));
        while let Some((name, by)) = queue.pop() {
            let (name, file) = match files.resolve(&name) {
                Found::Unit(name, file) => (name, file),
                Found::Masked => continue,
                Found::Missing => {
                    // A unit linked from somewhere else: its link is all
                    // there is in the unit directories.
                    let link = files.links.iter().find(|l| l.unit == name && l.by == by);
                    let Some(link) = link.filter(|l| src.file(&l.path).is_some()) else {
                        continue;
                    };
                    let path = link.path.clone();
                    (name, UnitFile { path, link: None })
                }
            };
            if let Some((_, starters)) = out.units.get_mut(&name) {
                starters.insert(by);
                continue;
            }
            let loaded = load(src, files, name.clone(), file);
            for need in &loaded.unit.needs {
                queue.push((need.clone(), name.clone()));
            }
            out.units.insert(name, (loaded, BTreeSet::from([by])));
        }
        for l in &files.links {
            if let Found::Unit(name, _) = files.resolve(&l.unit) {
                out.links.entry(name).or_default().push(l.path.clone());
            }
        }
        out
    }
}

fn is_package_file(path: &str) -> bool {
    PACKAGE_DIRS.iter().any(|d| path.starts_with(d))
}

fn report(src: &mut Source, manager: &Manager, files: &Files, started: Started) {
    let home = manager.owner().map(|a| a.path(""));
    let (mut idle, mut masked) = (0, 0);
    let mut out: Vec<(Loaded, BTreeSet<String>, bool)> = Vec::new();
    let mut activated = BTreeSet::new();
    // A template is started when one of its instances is.
    let mut used: BTreeSet<String> = started.units.keys().cloned().collect();
    used.extend(started.units.keys().filter_map(|n| template_of(n)));
    for (_, (loaded, by)) in started.units {
        if suffix(&loaded.name) != "service" && runs_something(&loaded.name) {
            activated.insert(activated_by(&loaded));
        }
        out.push((loaded, by, true));
    }
    for name in files.units.keys().filter(|n| runs_something(n)) {
        match files.resolve(name) {
            Found::Masked => masked += 1,
            Found::Unit(own, file) if own == *name && !used.contains(name) => {
                if is_package_file(&file.path) && !changed_in(files, name, home.as_deref()) {
                    idle += 1;
                } else if !activated.contains(name) {
                    out.push((load(src, files, own, file), BTreeSet::new(), false));
                }
            }
            _ => {}
        }
    }
    let mut left_out = 0;
    let mut listed = 0;
    for (loaded, by, enabled) in out {
        let from_home = |h: &String| {
            let links = started.links.get(&loaded.name).into_iter().flatten();
            let used = links.chain(&loaded.drop_ins).chain([&loaded.file.path]);
            used.into_iter().any(|p| p.starts_with(h.as_str()))
        };
        let generated = ["/etc/init.d/", "/etc/rc.d/"];
        if !runs_something(&loaded.name)
            || !home.as_ref().is_none_or(from_home)
            || generated
                .iter()
                .any(|d| loaded.unit.source_path.starts_with(d))
        {
            continue;
        }
        if listed == MAX_ENTRIES {
            left_out += 1;
            continue;
        }
        listed += 1;
        let entry = entry(src, manager, files, loaded, &by, enabled);
        src.push(entry);
    }
    if left_out > 0 {
        let msg = format!("{left_out} units not listed, over {MAX_ENTRIES}");
        src.warn("too_many_entries", &manager.dirs()[0], 0, &msg);
    }
    if matches!(manager, Manager::System) {
        src.count("systemd_units_not_started", idle);
        src.count("systemd_units_masked", masked);
    }
}

/// changed_in: a package's unit that nothing starts is worth a row when
/// this user has drop-ins for it.
fn changed_in(files: &Files, name: &str, home: Option<&str>) -> bool {
    home.is_some_and(|h| files.drop_ins_of(name).iter().any(|p| p.starts_with(h)))
}

/// activated_by is the unit that a timer, socket or path starts.
fn activated_by(l: &Loaded) -> String {
    if !l.unit.activates.is_empty() {
        return l.unit.activates.clone();
    }
    let stem = l.name.rsplit_once('.').map_or("", |(stem, _)| stem);
    format!("{stem}.service")
}

fn entry(
    src: &mut Source,
    manager: &Manager,
    files: &Files,
    mut loaded: Loaded,
    by: &BTreeSet<String>,
    enabled: bool,
) -> Entry {
    let owner = manager.owner();
    let st = src.file(&loaded.file.path).unwrap_or_default();
    let mut other_files = std::mem::take(&mut loaded.drop_ins);
    let mut schedule = loaded.unit.when.join("; ");
    let mut trigger = trigger(&loaded.name, manager, by);
    if suffix(&loaded.name) == "service" {
        schedule = by
            .iter()
            .filter(|b| !b.is_empty())
            .cloned()
            .collect::<Vec<_>>()
            .join(", ");
    } else {
        let target = activated_by(&loaded);
        let found = files.resolve(&target);
        // An accepting socket starts an instance of a template.
        let found = match (&found, target.strip_suffix(".service")) {
            (Found::Missing, Some(stem)) => files.resolve(&format!("{stem}@.service")),
            _ => found,
        };
        if let Found::Unit(name, file) = found {
            other_files.push(file.path.clone());
            let service = load(src, files, name, file);
            other_files.extend(service.drop_ins);
            loaded.unit.exec.extend(service.unit.exec);
            loaded.unit.user = service.unit.user;
            loaded.unit.dynamic_user = service.unit.dynamic_user;
            loaded.unit.preload |= service.unit.preload;
        }
    }
    if !enabled && trigger != "schedule" {
        trigger = "none";
    }
    let mut e = Entry::new("systemd", &loaded.file.path, &st)
        .of(owner)
        .commands(
            loaded
                .unit
                .exec
                .iter()
                .map(|(k, v)| (k.as_str(), v.as_str())),
        );
    match (manager, loaded.unit.user.as_str()) {
        (Manager::System, "" | "0") if loaded.unit.dynamic_user => e.user = "dynamic".into(),
        (Manager::System, "" | "0") => {}
        (Manager::System, user) => e.user = user.to_string(),
        (Manager::EveryUser, _) => {
            e.scope = "user";
            e.user.clear();
        }
        (Manager::User(_), _) => {}
    }
    e = e.check_commands().check_file(&st, owner);
    if loaded.unit.preload {
        flags::add(&mut e.flags, flags::PRELOAD, 0);
    }
    for path in &other_files {
        if let Some(st) = src.file(path) {
            e = e.check_file(&st, owner);
        }
    }
    Entry {
        name: loaded.name,
        trigger,
        schedule,
        enabled,
        other_files,
        ..e
    }
}

fn trigger(name: &str, manager: &Manager, by: &BTreeSet<String>) -> &'static str {
    let event = |b: &String| {
        let stem = b.trim_end_matches(".target");
        b.ends_with(".target") && (EVENT_TARGETS.contains(&stem) || stem.starts_with("initrd"))
    };
    match suffix(name) {
        "timer" => "schedule",
        "socket" | "path" => "event",
        _ if by.iter().all(event) => "event",
        _ if matches!(manager, Manager::System) => "boot",
        _ => "login",
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::entry::Item;
    use collector::fake::FakeHost;
    use collector::page::Page;

    const ETC: &str = "/etc/systemd/system";
    const LIB: &str = "/usr/lib/systemd/system";

    fn collected(host: &FakeHost, manager: &Manager) -> (BTreeMap<String, Entry>, Vec<Item>) {
        let page = Page::new(host, 0, 0, crate::entry::too_large);
        let mut src = Source::new(&page);
        collect(&mut src, manager);
        let mut entries = BTreeMap::new();
        let mut rest = Vec::new();
        for item in src.items {
            match item {
                Item::Entry(e) => assert!(entries.insert(e.name.clone(), *e).is_none()),
                other => rest.push(other),
            }
        }
        (entries, rest)
    }

    fn commands(e: &Entry) -> Vec<String> {
        let list = e.commands.iter();
        list.map(|c| format!("{}={}", c.directive, c.command))
            .collect()
    }

    #[test]
    fn what_starts_and_what_does_not() {
        let host = FakeHost::new(|p| !p.starts_with("/dev/") && !p.starts_with("/opt/"))
            .file(&format!("{LIB}/multi-user.target"), "[Unit]\nWants=dep.service gone.service\n")
            .link(&format!("{LIB}/default.target"), &format!("{LIB}/multi-user.target"))
            .file(&format!("{LIB}/dep.service"), "[Service]\nExecStart=/usr/bin/dep\n")
            .file(&format!("{LIB}/idle.service"), "[Service]\nExecStart=/usr/bin/idle\n")
            .file(&format!("{LIB}/ssh.service"), "[Unit]\nRequires=dep.service\n[Service]\nUser=svc\nEnvironment=T=s3cret\nExecPaths=/x\nExecStart=/usr/sbin/sshd \\\n # no\n -D\n[Install]\nAlias=sshd.service\n")
            .link(&format!("{ETC}/sshd.service"), &format!("{LIB}/ssh.service"))
            .link(&format!("{ETC}/multi-user.target.wants/ssh.service"), &format!("{LIB}/ssh.service"))
            .link(&format!("{ETC}/masked.service"), "/dev/null")
            .file(&format!("{ETC}/off.service"), "[Service]\nExecStart=/usr/bin/off\n")
            .file(&format!("{LIB}/bye.service"), "[Service]\nExecStart=/usr/bin/bye\n")
            .link(&format!("{LIB}/poweroff.target.wants/bye.service"), &format!("{LIB}/bye.service"))
            .file(&format!("{LIB}/getty@.service"), "[Service]\nExecStart=/sbin/agetty %I\n")
            .link(&format!("{ETC}/getty.target.wants/getty@tty1.service"), &format!("{LIB}/getty@.service"))
            .link(&format!("{ETC}/multi-user.target.wants/app.service"), "/opt/app/app.service")
            .file("/run/systemd/generator.late/old.service", "[Unit]\nSourcePath=/etc/init.d/old\n[Service]\nExecStart=/etc/init.d/old start\n");
        let (got, rest) = collected(&host, &Manager::System);
        let names: Vec<_> = got.keys().map(String::as_str).collect();
        assert_eq!(
            names,
            [
                "bye.service",
                "dep.service",
                "getty@tty1.service",
                "off.service",
                "ssh.service"
            ]
        );
        let ssh = &got["ssh.service"];
        assert_eq!(commands(ssh), ["ExecStart=/usr/sbin/sshd -D"]);
        assert_eq!(
            (ssh.user.as_str(), ssh.trigger, ssh.enabled),
            ("svc", "boot", true)
        );
        assert_eq!(ssh.schedule, "multi-user.target");
        assert_eq!(
            got["dep.service"].schedule,
            "multi-user.target, ssh.service"
        );
        assert_eq!(got["bye.service"].trigger, "event");
        assert_eq!(
            (got["off.service"].enabled, got["off.service"].trigger),
            (false, "none")
        );
        let rest = format!("{rest:?}");
        assert!(rest.contains("links to /opt/app/app.service"), "{rest}");
        assert!(
            rest.contains("\"systemd_units_not_started\", value: 1"),
            "{rest}"
        );
        assert!(
            rest.contains("\"systemd_units_masked\", value: 1"),
            "{rest}"
        );
        assert!(!format!("{got:?}").contains("s3cret"));
    }

    #[test]
    fn drop_ins_apply_in_name_order() {
        let host = FakeHost::new(|_| true)
            .file(
                &format!("{LIB}/a-b.service"),
                "[Service]\nExecStart=/usr/bin/a\nExecStop=/usr/bin/stop\n",
            )
            .link(
                &format!("{ETC}/multi-user.target.wants/a-b.service"),
                &format!("{LIB}/a-b.service"),
            )
            .file(
                &format!("{ETC}/a-b.service.d/20.conf"),
                "[Service]\nExecStart=\nExecStart=/tmp/x\nEnvironment=\"LD_PRELOAD=/x.so\"\n",
            )
            .file(
                &format!("{ETC}/a-.service.d/10.conf"),
                "[Service]\nExecStart=/usr/bin/lost\nUser=0\n",
            )
            .file(
                "/run/systemd/system/a-b.service.d/20.conf",
                "[Service]\nExecStart=/usr/bin/hidden\n",
            )
            .stat_as(&format!("{ETC}/a-b.service.d/20.conf"), |st| {
                st.mode = 0o666
            });
        let (got, _) = collected(&host, &Manager::System);
        let e = &got["a-b.service"];
        assert_eq!(commands(e), ["ExecStop=/usr/bin/stop", "ExecStart=/tmp/x"]);
        assert_eq!(e.other_files.len(), 2);
        let flags: Vec<_> = e.flags.iter().map(|f| f.flag).collect();
        assert_eq!(
            flags,
            [
                flags::RUNS_FROM_TEMP,
                flags::PRELOAD,
                flags::WRITABLE_BY_EVERYONE
            ]
        );
        assert_eq!(e.user, "root");
    }

    #[test]
    fn timers_and_sockets_show_their_service() {
        let host = FakeHost::new(|_| true)
            .file(
                &format!("{ETC}/a.timer"),
                "[Timer]\nOnBootSec=5\nOnCalendar=\nOnCalendar=daily\nOnUnitActiveSec=1h\n",
            )
            .file(
                &format!("{ETC}/a.service"),
                "[Service]\nUser=ann\nExecStart=/usr/bin/a\n",
            )
            .link(
                &format!("{ETC}/timers.target.wants/a.timer"),
                &format!("{ETC}/a.timer"),
            )
            .file(
                &format!("{LIB}/s.socket"),
                "[Socket]\nListenStream=/run/s\nAccept=yes\n",
            )
            .file(
                &format!("{LIB}/s@.service"),
                "[Service]\nExecStart=-/usr/bin/s\n",
            )
            .link(
                &format!("{ETC}/sockets.target.wants/s.socket"),
                &format!("{LIB}/s.socket"),
            );
        let (got, _) = collected(&host, &Manager::System);
        assert_eq!(got.keys().collect::<Vec<_>>(), ["a.timer", "s.socket"]);
        let a = &got["a.timer"];
        assert_eq!((a.trigger, a.user.as_str()), ("schedule", "ann"));
        assert_eq!(a.schedule, "OnCalendar=daily; OnUnitActiveSec=1h");
        assert_eq!(commands(a), ["ExecStart=/usr/bin/a"]);
        assert_eq!(commands(&got["s.socket"]), ["ExecStart=-/usr/bin/s"]);
        assert_eq!(got["s.socket"].trigger, "event");
    }

    #[test]
    fn a_user_has_only_what_is_their_own() {
        let ann = Account {
            user: "ann".into(),
            uid: Some(0),
            gid: Some(0),
            home: "/home/ann".into(),
            shell: "/bin/sh".into(),
            from_passwd: true,
        };
        let lib = "/usr/lib/systemd/user";
        let conf = "/home/ann/.config/systemd/user";
        let host = FakeHost::new(|_| true)
            .file(
                &format!("{lib}/p.service"),
                "[Service]\nExecStart=/usr/bin/p\n",
            )
            .file(
                &format!("{lib}/q.service"),
                "[Service]\nExecStart=/usr/bin/q\n",
            )
            .link(
                &format!("{lib}/default.target.wants/p.service"),
                &format!("{lib}/p.service"),
            )
            .link(
                &format!("{conf}/default.target.wants/q.service"),
                &format!("{lib}/q.service"),
            )
            .file(
                &format!("{conf}/own.service"),
                "[Service]\nExecStart=/home/ann/x\n",
            );
        let (got, _) = collected(&host, &Manager::User(&ann));
        assert_eq!(got.keys().collect::<Vec<_>>(), ["own.service", "q.service"]);
        assert_eq!(
            (got["q.service"].scope, got["q.service"].trigger),
            ("user", "login")
        );
        assert_eq!(got["q.service"].user, "ann");
        let (got, _) = collected(&host, &Manager::EveryUser);
        assert_eq!(got.keys().collect::<Vec<_>>(), ["p.service"]);
        assert_eq!(
            (got["p.service"].scope, got["p.service"].user.as_str()),
            ("user", "")
        );
    }
}

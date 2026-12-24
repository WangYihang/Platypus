//! What could be updated, from the lists the package manager already has.
//!
//! No command here refreshes a list, connects or changes a package, and an
//! answer that is not whole is "not known": no lists at all look like "nothing
//! to update" to apt, pacman and apk.

use crate::Backend;
use collector::host::ExecOutput;
use serde::Serialize;
use std::collections::{BTreeMap, BTreeSet, HashMap};

pub const MAX_UPDATES: usize = 2000;
pub const MAX_PATCHES: usize = 500;
const MAX_KEYS: usize = 500;
const MAX_KEY_BYTES: usize = 300_000;
const MAX_FIELD: usize = 200;
/// For the commands that load every list, and for the others.
const LONG_MS: u32 = 25_000;
const SHORT_MS: u32 = 8_000;

/// Whether an update fixes a security flaw.
#[derive(Serialize, Debug, Default, Clone, Copy, PartialEq)]
#[serde(rename_all = "snake_case")]
pub enum Security {
    Yes,
    No,
    /// The repository or the package manager does not say.
    #[default]
    NotMarked,
}

#[derive(Serialize, Debug, Default, Clone, PartialEq)]
pub struct Update {
    pub name: String,
    pub arch: String,
    pub installed: String,
    pub available: String,
    pub repository: String,
    pub security: Security,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub severity: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub advisory: String,
}

/// A patch of zypper: it may update several packages, and zypper does not
/// say which.
#[derive(Serialize, Debug, Default, Clone, PartialEq)]
pub struct Patch {
    pub name: String,
    pub severity: String,
}

/// A key in the RPM database, public like all of them.
#[derive(Serialize, Debug, Default, Clone, PartialEq)]
pub struct Key {
    pub id: String,
    /// The base64 of the OpenPGP key.
    pub public_key: String,
}

#[derive(Serialize, Debug, Default, Clone, PartialEq)]
pub struct Pending {
    pub manager: &'static str,
    /// Why the updates are not known; then there are none in the reply.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub unknown: String,
    pub updates: Vec<Update>,
    /// Also those that are not in the reply.
    pub updates_total: usize,
    /// Why it is not known which of them fix security flaws.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub security_unknown: String,
    /// Packages, or patches for zypper.
    pub security_total: usize,
    pub not_marked_total: usize,
    /// The patches of zypper that fix security flaws.
    pub patches: Vec<Patch>,
    pub keys: Vec<Key>,
    /// Why keys are missing.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub keys_unknown: String,
    /// Those of apt for automatic updates and for repositories without a
    /// signature.
    pub settings: BTreeMap<String, String>,
}

/// One command, with constant arguments.
pub struct Command<'a> {
    pub path: &'static str,
    pub args: &'a [&'static str],
    pub env: &'static [(&'static str, &'static str)],
    pub timeout_ms: u32,
}

pub trait Runner {
    fn run(&self, command: &Command) -> Result<ExecOutput, String>;
    /// The output of a constant script, None when it failed.
    fn shell(&self, script: &str) -> Option<String>;
}

pub const ENV: &[(&str, &str)] = &[("LC_ALL", "C"), ("PATH", "/usr/sbin:/usr/bin:/sbin:/bin")];
/// With it zypper leaves its lock alone, which stops every other zypper.
const ZYPPER_ENV: &[(&str, &str)] = &[
    ("LC_ALL", "C"),
    ("PATH", "/usr/sbin:/usr/bin:/sbin:/bin"),
    ("ZYPP_READONLY_HACK", "1"),
];

const fn long(path: &'static str, args: &'static [&'static str]) -> Command<'static> {
    Command {
        path,
        args,
        env: ENV,
        timeout_ms: LONG_MS,
    }
}

const fn short(path: &'static str, args: &'static [&'static str]) -> Command<'static> {
    Command {
        timeout_ms: SHORT_MS,
        ..long(path, args)
    }
}

// As root zypper asks the servers for their mirrors even with --no-refresh, so
// it runs as nobody, who can read the lists and not renew them.
const SETPRIV: &str = "/usr/bin/setpriv";
const NOBODY: [&str; 4] = ["--reuid=65534", "--regid=65534", "--clear-groups", ZYPPER];
const ZYPPER: &str = "/usr/bin/zypper";
const ZYPPER_UPDATES: &[&str] = &[
    "--non-interactive",
    "--no-refresh",
    "--xmlout",
    "list-updates",
];
const ZYPPER_PATCHES: &[&str] = &[
    "--non-interactive",
    "--no-refresh",
    "--xmlout",
    "list-patches",
];

fn zypper(host: &dyn Runner, args: &[&'static str]) -> Result<ExecOutput, String> {
    let as_nobody = [&NOBODY[..], args].concat();
    let (path, args) = match is_root(host) {
        true => (SETPRIV, &as_nobody[..]),
        false => (ZYPPER, args),
    };
    let got = host.run(&Command {
        path,
        args,
        env: ZYPPER_ENV,
        timeout_ms: LONG_MS,
    })?;
    match got.exit_code {
        // It left out the repositories that it has no lists of.
        106 => Err(NO_LISTS.into()),
        0 => whole(got),
        code => Err(failed("zypper", code, &got)),
    }
}

fn is_root(host: &dyn Runner) -> bool {
    host.shell("id -u").as_deref() == Some("0")
}

// Without the two options apt writes its cache, 110 MB, as root.
const APT_LIST: Command = long(
    "/usr/bin/apt",
    &[
        "-o",
        "Dir::Cache::pkgcache=",
        "-o",
        "Dir::Cache::srcpkgcache=",
        "list",
        "--upgradable",
        "-a",
    ],
);
const APT_POLICY: Command = long(
    "/usr/bin/apt-cache",
    &[
        "-o",
        "Dir::Cache::pkgcache=",
        "-o",
        "Dir::Cache::srcpkgcache=",
        "policy",
    ],
);
const APT_CONFIG: Command = short("/usr/bin/apt-config", &["dump"]);
// -C: without it dnf refreshes lists that have expired.
const DNF_LIST: Command = long(
    "/usr/bin/dnf",
    &[
        "-C",
        "-q",
        "--setopt=exit_on_lock=True",
        "list",
        "--upgrades",
    ],
);
const DNF_ADVISORIES: Command = long(
    "/usr/bin/dnf",
    &[
        "-C",
        "-q",
        "--setopt=exit_on_lock=True",
        "updateinfo",
        "list",
        "--updates",
    ],
);
const DNF5_LIST: Command = long("/usr/bin/dnf", &["-C", "-q", "list", "--upgrades"]);
const DNF5_ADVISORIES: Command = long(
    "/usr/bin/dnf",
    &["-C", "-q", "advisory", "list", "--updates", "--json"],
);
/// The yum of RHEL 7. On later ones it is another name for dnf.
const YUM: Command = long("/usr/bin/yum", &["-C", "-q", "check-update"]);
pub const RPM_INSTALLED: Command = short(
    "/usr/bin/rpm",
    &[
        "-qa",
        "--qf",
        "%{NAME}\\t%|EPOCH?{%{EPOCH}:}:{}|%{VERSION}-%{RELEASE}\\t%{ARCH}\\t%{SOURCERPM}\\n",
    ],
);
const RPM_KEYS: Command = short(
    "/usr/bin/rpm",
    &["-q", "gpg-pubkey", "--qf", ">%{VERSION}\\n%{PUBKEYS}\\n"],
);
const PACMAN: Command = long("/usr/bin/pacman", &["-Qu"]);
pub const APK_INSTALLED: Command = long("/sbin/apk", &["--no-network", "list", "--installed"]);
const APK: Command = long("/sbin/apk", &["--no-network", "list", "--upgradable"]);

pub const DPKG_INSTALLED: Command = long(
    "/usr/bin/dpkg-query",
    &["-W", "-f=${Package}\\t${Version}\\t${Architecture}\\t${source:Package}\\t${source:Version}\\t${db:Status-Abbrev}\\n"],
);
pub const PACMAN_INSTALLED: Command = long("/usr/bin/pacman", &["-Q"]);

const NO_LISTS: &str = "the host has no package lists, or not of all repositories";

/// pending asks the package manager of the host.
pub fn pending(host: &dyn Runner, manager: Backend) -> Pending {
    let mut out = Pending {
        manager: manager.name(),
        ..Default::default()
    };
    let got = updates(host, manager, &mut out);
    if matches!(manager, Backend::Dnf | Backend::Yum | Backend::Zypper) {
        rpm_keys(host, &mut out);
    }
    let mut updates = match got {
        Ok(updates) => updates,
        Err(why) => {
            out.unknown = cut(&why);
            out.security_unknown = String::new();
            return out;
        }
    };
    let security = match manager {
        Backend::Dnf => dnf_security(host, &mut updates),
        Backend::Zypper => zypper_security(host, &mut out),
        _ => Ok(()),
    };
    if let Err(why) = security {
        out.security_unknown = cut(&why);
    }
    let count = |s: Security| updates.iter().filter(|u| u.security == s).count();
    if manager != Backend::Zypper {
        out.security_total = count(Security::Yes);
        out.not_marked_total = count(Security::NotMarked);
    }
    out.updates_total = updates.len();
    // Those that matter stay when there are too many.
    updates.sort_by_key(|u| u.security != Security::Yes);
    updates.truncate(MAX_UPDATES);
    out.updates = updates;
    out
}

/// updates returns all of them, or why they are not known. out gets what the
/// manager says besides.
pub fn updates(
    host: &dyn Runner,
    manager: Backend,
    out: &mut Pending,
) -> Result<Vec<Update>, String> {
    match manager {
        Backend::Apt => apt(host, out),
        Backend::Dnf => dnf(host),
        Backend::Yum => yum(host, out),
        Backend::Zypper => Ok(parse_zypper(&zypper(host, ZYPPER_UPDATES)?.stdout)),
        Backend::Pacman => pacman(host, out),
        Backend::Apk => apk(host, out),
    }
}

/// answer is what a command printed when it did what it was asked for.
fn answer(host: &dyn Runner, command: &Command) -> Result<ExecOutput, String> {
    let out = host.run(command)?;
    if out.exit_code != 0 {
        let name = command.path.rsplit('/').next().unwrap_or_default();
        return Err(failed(name, out.exit_code, &out));
    }
    whole(out)
}

fn failed(name: &str, code: i32, out: &ExecOutput) -> String {
    let said = match out.stderr.trim() {
        "" => xml_error(&out.stdout),
        said => said,
    };
    let said = said.lines().next().unwrap_or_default();
    format!("{name}: exit code {code}: {said}")
}

fn whole(out: ExecOutput) -> Result<ExecOutput, String> {
    match out.stdout_truncated {
        true => Err("the package manager printed too much".into()),
        false => Ok(out),
    }
}

fn cut(s: &str) -> String {
    collector::text::clean(s.trim(), MAX_FIELD)
}

fn apt(host: &dyn Runner, out: &mut Pending) -> Result<Vec<Update>, String> {
    if let Ok(config) = answer(host, &APT_CONFIG) {
        out.settings = parse_settings(&config.stdout);
    }
    let marks = Archives::parse(&answer(host, &APT_POLICY)?.stdout);
    if marks.by_name.is_empty() {
        return Err(NO_LISTS.into());
    }
    if marks.with_security.is_empty() {
        out.security_unknown =
            "no repository for security updates is set up, or its list is missing".into();
    }
    Ok(parse_apt(&answer(host, &APT_LIST)?.stdout, &marks))
}

/// What makes apt take packages that nobody signed.
const UNSIGNED: &[&str] = &[
    "APT::Get::AllowUnauthenticated",
    "Acquire::AllowInsecureRepositories",
    "Acquire::AllowWeakRepositories",
    "Acquire::AllowDowngradeToInsecureRepositories",
];

fn parse_settings(stdout: &str) -> BTreeMap<String, String> {
    let settings = stdout.lines().filter_map(|l| {
        let (name, value) = l.split_once(' ')?;
        let value = value.trim_end_matches(';').trim_matches('"');
        let wanted = name.starts_with("APT::Periodic::") || UNSIGNED.contains(&name);
        wanted.then(|| (cut(name), cut(value)))
    });
    settings.take(50).collect()
}

/// The archives apt has lists of, such as noble-security, and whose they are.
#[derive(Default)]
struct Archives {
    by_name: HashMap<String, BTreeSet<String>>,
    /// The origins that have an archive for security updates, so that
    /// their other archives say "no".
    with_security: BTreeSet<String>,
}

fn is_security(archive: &str) -> bool {
    archive.ends_with("-security")
}

impl Archives {
    /// parse reads "release v=24.04,o=Ubuntu,a=noble-security,n=noble,...".
    fn parse(policy: &str) -> Self {
        let mut out = Archives::default();
        for line in policy.lines() {
            let Some(release) = line.trim().strip_prefix("release ") else {
                continue;
            };
            let field = |key: &str| {
                let mut fields = release.split(',');
                fields.find_map(|f| f.strip_prefix(key)).unwrap_or_default()
            };
            let (archive, origin) = (field("a=").to_string(), field("o=").to_string());
            if archive == "now" {
                continue;
            }
            if is_security(&archive) {
                out.with_security.insert(origin.clone());
            }
            out.by_name.entry(archive).or_default().insert(origin);
        }
        out
    }

    fn security(&self, archives: &str) -> Security {
        let marked = |a: &str| {
            let origins = self.by_name.get(a);
            origins.is_some_and(|o| o.is_subset(&self.with_security))
        };
        if archives.split(',').any(is_security) {
            Security::Yes
        } else if archives.split(',').any(marked) {
            Security::No
        } else {
            Security::NotMarked
        }
    }
}

/// parse_apt reads a block per package: the version to install, those in
/// between, the installed one, older ones.
///
///   vim/noble-updates 2:9.1.3 amd64 [upgradable from: 2:9.1.1]
///   vim/noble-security 2:9.1.2 amd64
///   vim/now 2:9.1.1 amd64 [installed,upgradable to: 2:9.1.3]
fn parse_apt(stdout: &str, marks: &Archives) -> Vec<Update> {
    let mut out: Vec<Update> = Vec::new();
    let mut newer = false;
    for line in stdout.lines() {
        let cols: Vec<&str> = line.split_whitespace().collect();
        let [first, version, arch, ..] = cols[..] else {
            newer = false;
            continue;
        };
        let Some((name, archives)) = first.split_once('/') else {
            continue;
        };
        if let Some((_, from)) = line.split_once("[upgradable from: ") {
            newer = true;
            out.push(Update {
                name: cut(name),
                arch: cut(arch),
                installed: cut(from.trim_end().trim_end_matches(']')),
                available: cut(version),
                repository: cut(archives),
                security: marks.security(archives),
                ..Default::default()
            });
        } else if line.contains("[installed") {
            newer = false;
        } else if newer && marks.security(archives) == Security::Yes {
            // The fix is in a version that a later one replaced.
            if let Some(update) = out.last_mut() {
                update.security = Security::Yes;
            }
        }
    }
    out
}

/// is_dnf5 follows the link: dnf 5 cannot even print its version for a user
/// without a home.
fn is_dnf5(host: &dyn Runner) -> bool {
    let path = host.shell("readlink -f /usr/bin/dnf");
    path.is_some_and(|p| p.ends_with("/dnf5"))
}

fn dnf(host: &dyn Runner) -> Result<Vec<Update>, String> {
    let five = is_dnf5(host);
    if five && !is_root(host) {
        return Err(
            "dnf 5 would first copy all package lists for a user other than root; run the agent as root"
                .into(),
        );
    }
    let list = if five { &DNF5_LIST } else { &DNF_LIST };
    let mut updates = parse_dnf(&answer(host, list)?.stdout);
    installed_versions(host, &mut updates);
    Ok(updates)
}

/// dnf_security marks the updates that an advisory names, or says why not.
fn dnf_security(host: &dyn Runner, updates: &mut [Update]) -> Result<(), String> {
    let found = match is_dnf5(host) {
        true => parse_dnf5_advisories(&answer(host, &DNF5_ADVISORIES)?.stdout)?,
        false => parse_dnf_advisories(&answer(host, &DNF_ADVISORIES)?.stdout),
    };
    mark(updates, &found);
    let marked = |u: &Update| u.security != Security::NotMarked;
    if !updates.is_empty() && !updates.iter().any(marked) {
        return Err("the repositories have no advisories for these updates".into());
    }
    Ok(())
}

/// yum exits with 100 when there are updates.
fn yum(host: &dyn Runner, out: &mut Pending) -> Result<Vec<Update>, String> {
    let got = whole(host.run(&YUM)?)?;
    if got.exit_code != 0 && got.exit_code != 100 {
        return Err(format!(
            "yum: {}",
            got.stderr.trim().lines().last().unwrap_or_default()
        ));
    }
    out.security_unknown = "not asked: this yum needs a plugin for it".into();
    let mut updates = parse_dnf(&got.stdout);
    installed_versions(host, &mut updates);
    Ok(updates)
}

/// installed_versions fills in what dnf does not say.
fn installed_versions(host: &dyn Runner, updates: &mut [Update]) {
    let listed = answer(host, &RPM_INSTALLED).unwrap_or_default().stdout;
    let packages = crate::parse_tabs(&listed);
    let key = |name: &str, arch: &str| format!("{name}.{arch}");
    let versions: HashMap<_, _> = packages
        .iter()
        .map(|p| (key(&p.name, &p.arch), &p.version))
        .collect();
    for u in updates {
        if let Some(version) = versions.get(&key(&u.name, &u.arch)) {
            u.installed = cut(version);
        }
    }
}

/// parse_dnf reads "bash.x86_64  5.2.22-1.fc40  updates" lines. A long name
/// may have a line of its own.
fn parse_dnf(stdout: &str) -> Vec<Update> {
    let mut out = Vec::new();
    let mut cols: Vec<&str> = Vec::new();
    for line in stdout.lines() {
        let lower = line.trim().to_ascii_lowercase();
        if lower.starts_with("obsoleting ") {
            break;
        }
        if lower.starts_with("available upgrades") || lower.starts_with("last metadata") {
            continue;
        }
        cols.extend(line.split_whitespace());
        if cols.len() < 3 {
            continue;
        }
        if let Some((name, arch)) = cols[0].rsplit_once('.') {
            out.push(Update {
                name: cut(name),
                arch: cut(arch),
                available: cut(cols[1]),
                repository: cut(cols[2]),
                ..Default::default()
            });
        }
        cols.clear();
    }
    out
}

#[derive(Debug, PartialEq)]
struct Advisory {
    id: String,
    /// The package without its version: name.arch.
    package: String,
    security: bool,
    severity: String,
}

/// package_of takes the version out of name-version-release.arch.
fn package_of(nevra: &str) -> Option<String> {
    let (rest, arch) = nevra.rsplit_once('.')?;
    let (rest, _release) = rest.rsplit_once('-')?;
    let (name, _version) = rest.rsplit_once('-')?;
    Some(format!("{name}.{arch}"))
}

/// parse_dnf_advisories reads
/// "RLSA-2026:100686 Important/Sec. curl-minimal-7.76.1-44.el9_9.1.x86_64";
/// the others have "bugfix" or "enhancement" in the middle.
fn parse_dnf_advisories(stdout: &str) -> Vec<Advisory> {
    let line = |l: &str| {
        let cols: Vec<&str> = l.split_whitespace().collect();
        let [id, kind, nevra] = cols[..] else {
            return None;
        };
        let severity = kind.strip_suffix("/Sec.");
        Some(Advisory {
            id: cut(id),
            package: package_of(nevra)?,
            security: severity.is_some() || kind == "security",
            severity: severity_name(severity.unwrap_or_default()),
        })
    };
    stdout.lines().filter_map(line).collect()
}

fn parse_dnf5_advisories(stdout: &str) -> Result<Vec<Advisory>, String> {
    #[derive(serde::Deserialize)]
    struct Row {
        name: String,
        #[serde(rename = "type")]
        kind: String,
        severity: String,
        nevra: String,
    }
    if stdout.trim().is_empty() {
        return Ok(Vec::new());
    }
    let rows: Vec<Row> =
        serde_json::from_str(stdout).map_err(|e| format!("dnf: its advisories: {e}"))?;
    let advisory = |r: Row| {
        Some(Advisory {
            package: package_of(&r.nevra)?,
            id: cut(&r.name),
            security: r.kind == "security",
            severity: severity_name(&r.severity),
        })
    };
    Ok(rows.into_iter().filter_map(advisory).collect())
}

const SEVERITIES: &[&str] = &["low", "moderate", "important", "critical"];

/// severity_name is empty for one that says nothing, such as None.
fn severity_name(s: &str) -> String {
    let s = s.to_ascii_lowercase();
    match SEVERITIES.contains(&s.as_str()) {
        true => s,
        false => String::new(),
    }
}

/// mark gives each update the worst advisory for its package. An update that
/// no advisory names is not marked.
fn mark(updates: &mut [Update], advisories: &[Advisory]) {
    let rank = |a: &Advisory| {
        let severity = SEVERITIES.iter().position(|s| *s == a.severity);
        (a.security, severity.map_or(0, |i| i + 1))
    };
    let mut worst: HashMap<&str, &Advisory> = HashMap::new();
    for a in advisories {
        let known = worst.entry(&a.package).or_insert(a);
        if rank(a) > rank(known) {
            *known = a;
        }
    }
    for u in updates {
        let Some(a) = worst.get(format!("{}.{}", u.name, u.arch).as_str()) else {
            continue;
        };
        u.advisory = a.id.clone();
        u.security = Security::No;
        if a.security {
            u.security = Security::Yes;
            u.severity = a.severity.clone();
        }
    }
}

fn zypper_security(host: &dyn Runner, out: &mut Pending) -> Result<(), String> {
    let mut patches = parse_patches(&zypper(host, ZYPPER_PATCHES)?.stdout);
    out.security_total = patches.len();
    patches.truncate(MAX_PATCHES);
    out.patches = patches;
    Ok(())
}

/// tags are the attributes of each <update ...> and <source ...>, as zypper
/// writes them: in double quotes, with < and > escaped.
fn tags<'a>(xml: &'a str, name: &'a str) -> impl Iterator<Item = (usize, &'a str)> + 'a {
    let open = format!("<{name} ");
    let mut at = 0;
    std::iter::from_fn(move || {
        let start = at + xml[at..].find(&open)? + open.len();
        let end = start + xml[start..].find('>')?;
        at = end;
        Some((start, &xml[start..end]))
    })
}

fn attribute(tag: &str, name: &str) -> String {
    let open = format!(" {name}=\"");
    let tag = format!(" {tag}");
    let value = tag.split_once(&open).and_then(|(_, v)| v.split_once('"'));
    let value = value.map_or("", |(v, _)| v);
    let value = value.replace("&lt;", "<").replace("&gt;", ">");
    let value = value.replace("&quot;", "\"").replace("&apos;", "'");
    cut(&value.replace("&amp;", "&"))
}

fn xml_error(xml: &str) -> &str {
    let rest = xml.split_once("<message type=\"error\">");
    let message = rest.and_then(|(_, r)| r.split_once("</message>"));
    message.map_or("", |(m, _)| m.trim())
}

fn parse_zypper(xml: &str) -> Vec<Update> {
    let mut sources = tags(xml, "source").peekable();
    let mut out = Vec::new();
    for (at, tag) in tags(xml, "update") {
        while sources.next_if(|(s, _)| *s < at).is_some() {}
        if attribute(tag, "kind") != "package" {
            continue;
        }
        let source = sources.peek().map_or("", |(_, tag)| tag);
        out.push(Update {
            name: attribute(tag, "name"),
            arch: attribute(tag, "arch"),
            installed: attribute(tag, "edition-old"),
            available: attribute(tag, "edition"),
            repository: attribute(source, "alias"),
            ..Default::default()
        });
    }
    out
}

/// parse_patches returns the needed ones for security, the worst first.
fn parse_patches(xml: &str) -> Vec<Patch> {
    let needed = tags(xml, "update").filter(|(_, t)| {
        attribute(t, "category") == "security" && attribute(t, "status") == "needed"
    });
    let mut out: Vec<Patch> = needed
        .map(|(_, t)| Patch {
            name: attribute(t, "name"),
            severity: severity_name(&attribute(t, "severity")),
        })
        .collect();
    let rank = |p: &Patch| SEVERITIES.iter().position(|s| *s == p.severity);
    out.sort_by_key(|p| std::cmp::Reverse(rank(p)));
    out
}

const NEVER_MARKED: &str = "this package manager does not mark security updates";

/// pacman exits with 1 when there is nothing to update.
fn pacman(host: &dyn Runner, out: &mut Pending) -> Result<Vec<Update>, String> {
    let got = whole(host.run(&PACMAN)?)?;
    if got.stderr.contains("does not exist") {
        return Err(NO_LISTS.into());
    }
    if got.stderr.contains("error:") || got.exit_code > 1 {
        return Err(format!("pacman: {}", got.stderr.trim()));
    }
    out.security_unknown = NEVER_MARKED.into();
    Ok(parse_pacman(&got.stdout))
}

/// parse_pacman reads "bash 5.2.026 -> 5.2.030", with "[ignored]" after it for
/// one that is held.
fn parse_pacman(stdout: &str) -> Vec<Update> {
    let line = |l: &str| {
        let cols: Vec<&str> = l.split_whitespace().collect();
        let [name, installed, "->", available, ..] = cols[..] else {
            return None;
        };
        Some(Update {
            name: cut(name),
            installed: cut(installed),
            available: cut(available),
            ..Default::default()
        })
    };
    stdout.lines().filter_map(line).collect()
}

/// apk exits with 0 and warns when it has no list.
fn apk(host: &dyn Runner, out: &mut Pending) -> Result<Vec<Update>, String> {
    let got = answer(host, &APK)?;
    if got.stderr.contains("WARNING: opening") {
        return Err(NO_LISTS.into());
    }
    out.security_unknown = NEVER_MARKED.into();
    Ok(parse_apk(&got.stdout))
}

/// split_apk takes name-version-r0 apart.
pub fn split_apk(package: &str) -> Option<(&str, &str)> {
    let release = package.rfind('-')?;
    let version = package[..release].rfind('-')?;
    Some((&package[..version], &package[version + 1..]))
}

/// parse_apk reads
/// "zlib-1.4-r0 x86_64 {zlib} (Zlib) [upgradable from: zlib-1.3.2-r1]".
fn parse_apk(stdout: &str) -> Vec<Update> {
    let line = |l: &str| {
        let (_, from) = l.split_once("[upgradable from: ")?;
        let mut cols = l.split_whitespace();
        let (name, available) = split_apk(cols.next()?)?;
        let (_, installed) = split_apk(from.trim_end().trim_end_matches(']'))?;
        Some(Update {
            name: cut(name),
            arch: cut(cols.next()?),
            installed: cut(installed),
            available: cut(available),
            ..Default::default()
        })
    };
    stdout.lines().filter_map(line).collect()
}

fn rpm_keys(host: &dyn Runner, out: &mut Pending) {
    let got = match host.run(&RPM_KEYS).and_then(whole) {
        Ok(got) => got,
        Err(why) => {
            out.keys_unknown = cut(&why);
            return;
        }
    };
    // It exits with 1 and says so when there is none.
    if got.exit_code != 0 && !got.stdout.contains("is not installed") {
        out.keys_unknown = cut(&got.stderr);
        return;
    }
    let mut bytes = 0;
    for key in got.stdout.split('>').skip(1) {
        let (id, body) = key.split_once('\n').unwrap_or((key, ""));
        let public_key: String = body.split_whitespace().collect();
        bytes += public_key.len();
        if out.keys.len() == MAX_KEYS || bytes > MAX_KEY_BYTES {
            out.keys_unknown = "only some of the keys are listed: there are too many".into();
            return;
        }
        out.keys.push(Key {
            id: cut(id),
            public_key,
        });
    }
}

#[cfg(test)]
#[path = "pending_test.rs"]
mod tests;

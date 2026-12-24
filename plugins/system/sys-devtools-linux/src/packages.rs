//! The packages of the distribution that hold a tool.

use crate::item::Source;
use crate::tools::{number, TOOLS};
use collector::host::{read_file, stat_file, ExecOutput, Host, HostError};

/// Runs rpm with these arguments.
pub type Rpm<'a> = &'a dyn Fn(&[String]) -> Result<ExecOutput, HostError>;

const MAX_DATABASE: usize = 32 << 20;
const MAX_ENTRIES: usize = 20_000;
const DPKG: &str = "/var/lib/dpkg/status";
const APK: &[&str] = &["/lib/apk/db/installed", "/usr/lib/apk/db/installed"];
const PACMAN: &str = "/var/lib/pacman/local";

#[derive(Debug, Clone, Default, PartialEq)]
pub struct Package {
    pub name: String,
    pub version: String,
    pub arch: String,
}

/// packages are those named in TOOLS. A system has one kind of database;
/// that of RPM is no text, so there rpm is asked.
pub fn packages(host: &dyn Host, src: &mut Source, rpm: Rpm) -> Vec<Package> {
    if let Some(text) = database(host, src, DPKG) {
        return stanzas(&text, ["Package: ", "Version: ", "Architecture: "]);
    }
    for path in APK {
        if let Some(text) = database(host, src, path) {
            return stanzas(&text, ["P:", "V:", "A:"]);
        }
    }
    let entries = src.list(PACMAN, MAX_ENTRIES);
    if !entries.is_empty() {
        return entries.iter().filter_map(|e| pacman(&e.name)).collect();
    }
    match rpm(&rpm_args()) {
        Ok(out) if out.exit_code == 0 => out.stdout.lines().filter_map(rpm_line).collect(),
        Ok(out) => {
            let msg = format!("packages not known: rpm ended with {}", out.exit_code);
            src.warn("rpm", "/usr/bin/rpm", 0, &msg);
            Vec::new()
        }
        Err(e) => src.ok("/usr/bin/rpm", Err(e)).unwrap_or_default(),
    }
}

fn database(host: &dyn Host, src: &mut Source, path: &str) -> Option<String> {
    let read = stat_file(host, path).and_then(|st| read_file(host, path, st.size, MAX_DATABASE));
    let (data, more) = src.ok(path, read)?;
    if more {
        src.warn("file_too_large", path, 0, "only the first 32 MiB were read");
    }
    Some(String::from_utf8_lossy(&data).into_owned())
}

fn wanted(name: &str) -> bool {
    let mut patterns = TOOLS.iter().flat_map(|t| t.packages);
    patterns.any(|(pattern, _)| number(pattern, name).is_some())
}

/// stanzas reads packages from groups of lines with these beginnings.
fn stanzas(text: &str, keys: [&str; 3]) -> Vec<Package> {
    let mut out = Vec::new();
    for stanza in text.split("\n\n") {
        let field = |key: &str| {
            let value = stanza.lines().find_map(|l| l.strip_prefix(key));
            value.unwrap_or_default().trim().to_string()
        };
        // Of a package that was removed, dpkg keeps the settings.
        let status = field("Status: ");
        let name = field(keys[0]);
        if wanted(&name) && (status.is_empty() || status.ends_with(" installed")) {
            out.push(Package {
                name,
                version: field(keys[1]),
                arch: field(keys[2]),
            });
        }
    }
    out
}

/// pacman reads the name of a directory: git-2.51.0-1.
fn pacman(entry: &str) -> Option<Package> {
    let (rest, release) = entry.rsplit_once('-')?;
    let (name, version) = rest.rsplit_once('-')?;
    wanted(name).then(|| Package {
        name: name.to_string(),
        version: format!("{version}-{release}"),
        arch: String::new(),
    })
}

fn rpm_args() -> Vec<String> {
    let format = "%{NAME}\\t%{VERSION}-%{RELEASE}\\t%{ARCH}\\n";
    let mut args = vec!["-qa".to_string(), "--queryformat".into(), format.into()];
    let patterns = TOOLS.iter().flat_map(|t| t.packages);
    args.extend(patterns.map(|(name, _)| name.replace('#', "[0-9]*")));
    args
}

fn rpm_line(line: &str) -> Option<Package> {
    let mut parts = line.split('\t').map(str::to_string);
    let (name, version, arch) = (parts.next()?, parts.next()?, parts.next()?);
    wanted(&name).then_some(Package {
        name,
        version,
        arch,
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    fn package(name: &str, version: &str, arch: &str) -> Package {
        Package {
            name: name.into(),
            version: version.into(),
            arch: arch.into(),
        }
    }

    #[test]
    fn reads_the_databases() {
        let dpkg = "Package: git\nStatus: install ok installed\nArchitecture: amd64\nVersion: 1:2.43.0-1\n\n\
            Package: gitk\nStatus: install ok installed\nVersion: 1\n\n\
            Package: helm\nStatus: deinstall ok config-files\nVersion: 3.1\n\n";
        let keys = ["Package: ", "Version: ", "Architecture: "];
        assert_eq!(stanzas(dpkg, keys), [package("git", "1:2.43.0-1", "amd64")]);
        let apk = "C:Q1=\nP:php83\nV:8.3.1-r0\nA:x86_64\nF:usr\n\nP:musl\nV:1\nA:x86_64\n";
        assert_eq!(
            stanzas(apk, ["P:", "V:", "A:"]),
            [package("php83", "8.3.1-r0", "x86_64")]
        );
        assert_eq!(
            pacman("docker-1:28.5.1-1"),
            Some(package("docker", "1:28.5.1-1", ""))
        );
        assert_eq!(
            (pacman("ALPM_DB_VERSION"), pacman("git-lfs-3.7-1")),
            (None, None)
        );
        assert_eq!(
            rpm_line("python3.12\t3.12.1-2.fc43\tx86_64"),
            Some(package("python3.12", "3.12.1-2.fc43", "x86_64"))
        );
        assert_eq!((rpm_line("git-lfs\t1\tx"), rpm_line("git")), (None, None));
    }

    /// rpm gets patterns from TOOLS and nothing else.
    #[test]
    fn rpm_is_only_asked() {
        let args = rpm_args();
        assert_eq!(args[..2], ["-qa", "--queryformat"]);
        assert!(args[3..].iter().all(|a| !a.starts_with('-')), "{args:?}");
        assert!(args.iter().any(|a| a == "python[0-9]*-minimal"));
    }
}

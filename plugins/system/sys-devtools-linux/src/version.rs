//! Versions as they are written in files and names.

/// upstream takes the epoch and the distribution's part from the version of
/// a package: 1:2.43.0-1ubuntu7.5 is 2.43.0.
pub fn upstream(package_version: &str) -> &str {
    let v = package_version
        .split_once(':')
        .map_or(package_version, |(_, v)| v);
    let v = v.rsplit_once('-').map_or(v, |(v, _)| v);
    v.split(['+', '~']).next().unwrap_or(v)
}

/// quoted is the text between the first two quotes after key at the start
/// of a line.
pub fn quoted<'a>(text: &'a str, key: &str) -> Option<&'a str> {
    let mut lines = text.lines();
    let rest = lines.find_map(|l| l.trim_start().strip_prefix(key))?;
    rest.split('"').nth(1)
}

/// node reads node_version.h.
pub fn node(text: &str) -> Option<String> {
    let part = |name: &str| {
        let key = format!("#define NODE_{name}_VERSION ");
        let value = text.lines().find_map(|l| l.strip_prefix(&key))?;
        value.trim().parse::<u32>().ok()
    };
    let (major, minor, patch) = (part("MAJOR")?, part("MINOR")?, part("PATCH")?);
    Some(format!("{major}.{minor}.{patch}"))
}

/// go reads the first line of VERSION: go1.24.7.
pub fn go(text: &str) -> Option<&str> {
    let first = text.lines().next()?.trim().strip_prefix("go")?;
    first
        .starts_with(|c: char| c.is_ascii_digit())
        .then_some(first)
}

/// rustc reads the manifest of a toolchain.
pub fn rustc(text: &str) -> Option<&str> {
    let (_, rest) = text.split_once("[pkg.rustc]")?;
    let version = quoted(rest.split("\n[").next()?, "version = ")?;
    version.split(' ').next()
}

/// pick is the version that a setting such as "3.12" or "v20" means: the one
/// of that name, or the newest that begins with it.
pub fn pick<'a>(names: &[&'a str], wanted: &str) -> Option<&'a str> {
    let plain = |s: &str| s.strip_prefix('v').unwrap_or(s).to_string();
    let wanted = plain(wanted.trim());
    if wanted.is_empty() {
        return None;
    }
    if let Some(name) = names.iter().find(|n| plain(n) == wanted) {
        return Some(name);
    }
    let begins = format!("{wanted}.");
    let within = names.iter().filter(|n| plain(n).starts_with(&begins));
    within.max_by_key(|n| numbers(n)).copied()
}

pub fn numbers(name: &str) -> Vec<u64> {
    let parts = name.split(|c: char| !c.is_ascii_digit());
    parts.filter_map(|p| p.parse().ok()).collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn versions_of_packages() {
        for (full, want) in [
            ("1:2.43.0-1ubuntu7.5", "2.43.0"),
            ("18.19.1+dfsg-6ubuntu5", "18.19.1"),
            ("5:29.10.1-1~ubuntu.24.04~noble", "29.10.1"),
            ("5.38.2-3.2ubuntu0.2", "5.38.2"),
            ("2.45.2-r0", "2.45.2"),
            ("3.12.3", "3.12.3"),
            ("", ""),
        ] {
            assert_eq!(upstream(full), want);
        }
    }

    #[test]
    fn versions_in_files() {
        let h = "#define NODE_MAJOR_VERSION 22\n#define NODE_MINOR_VERSION 24\n#define NODE_PATCH_VERSION 0\n";
        assert_eq!(node(h).as_deref(), Some("22.24.0"));
        assert_eq!(node("#define NODE_MAJOR_VERSION x"), None);
        assert_eq!(go("go1.24.7\ntime 2025\n"), Some("1.24.7"));
        assert_eq!((go("devel x"), go("")), (None, None));
        let toml = "[pkg.cargo]\nversion = \"0.98.0 (a)\"\n[pkg.rustc]\nversion = \"1.97.0 (2d 2026)\"\n[pkg.x]\n";
        assert_eq!(rustc(toml), Some("1.97.0"));
        assert_eq!(rustc("[pkg.rustc]\n[pkg.x]\nversion = \"1\"\n"), None);
        assert_eq!(
            quoted("A=1\nJAVA_VERSION=\"21.0.1\"\n", "JAVA_VERSION="),
            Some("21.0.1")
        );
    }

    #[test]
    fn settings_name_versions() {
        let names = ["v18.2.0", "v20.9.0", "v20.10.1"];
        for (wanted, want) in [
            ("20", Some("v20.10.1")),
            ("v20.9.0\n", Some("v20.9.0")),
            ("2", None),
            ("lts/*", None),
            ("", None),
        ] {
            assert_eq!(pick(&names, wanted), want, "{wanted}");
        }
    }
}

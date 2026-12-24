//! The repositories of pacman and apk.

use crate::ini;
use crate::item::{short, Repository, Signed};

pub const CONFIG: &str = "/etc/pacman.conf";

/// parse reads pacman.conf. include returns the text of a file it names.
pub fn parse(text: &str, mut include: impl FnMut(&str) -> String) -> Vec<Repository> {
    let sections = ini::parse(text, false);
    let level = |name: &str| {
        let found = sections.iter().filter(|s| s.name == name);
        let levels = found.flat_map(|s| s.all("SigLevel").flat_map(str::split_whitespace));
        levels.collect::<Vec<_>>()
    };
    let general = level("options");
    let mut out = Vec::new();
    for s in sections.iter().filter(|s| s.name != "options") {
        let levels = [&general[..], &level(&s.name)[..]].concat();
        let mut repo = Repository {
            manager: "pacman",
            name: short(&s.name),
            enabled: true,
            signed: Signed::Yes,
            path: CONFIG.to_string(),
            line: s.line,
            ..Default::default()
        };
        if let Some(why) = unsigned(&levels) {
            repo.signed = Signed::No;
            repo.setting = short(&format!("SigLevel = {why}"));
        }
        s.all("Server").for_each(|url| repo.add_url(url));
        for path in s.all("Include") {
            // The section goes on in the file.
            let text = format!("[{}]\n{}", s.name, include(path));
            for included in ini::parse(&text, false) {
                included.all("Server").for_each(|url| repo.add_url(url));
            }
        }
        out.push(repo);
    }
    out
}

/// unsigned returns the level that lets a package in that nobody trusted
/// signed. The last one of a kind counts, and those of the database say
/// nothing about packages.
fn unsigned<'a>(levels: &[&'a str]) -> Option<&'a str> {
    let (mut check, mut trust) = (None, None);
    for level in levels {
        match level.strip_prefix("Package").unwrap_or(level) {
            "Never" | "Optional" => check = Some(*level),
            "Required" => check = None,
            "TrustAll" => trust = Some(*level),
            "TrustedOnly" => trust = None,
            _ => {}
        }
    }
    check.or(trust)
}

/// parse_apk reads an address a line, with a "@name " in front for one that is
/// only used by name. apk has no setting to take unsigned packages.
pub fn parse_apk(path: &str, text: &str) -> Vec<Repository> {
    let mut out = Vec::new();
    for (i, line) in text.lines().enumerate() {
        let line = line.trim();
        if line.is_empty() || line.starts_with('#') {
            continue;
        }
        let tag = line
            .strip_prefix('@')
            .and_then(|l| l.split_once(char::is_whitespace));
        let (tag, url) = tag.unwrap_or(("", line));
        let mut repo = Repository {
            manager: "apk",
            name: short(tag),
            enabled: true,
            signed: Signed::Yes,
            path: path.to_string(),
            line: i + 1,
            ..Default::default()
        };
        repo.add_url(url);
        out.push(repo);
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn levels() {
        let text = "[options]
SigLevel    = Required DatabaseOptional
[core]
  Include = /etc/pacman.d/mirrorlist
[local]
SigLevel = Optional TrustAll
Server = https://u:secret@example.com/$repo
[never]
SigLevel = PackageNever
[database]
SigLevel = DatabaseNever
#[testing]
";
        let got = parse(text, |path| {
            assert_eq!(path, "/etc/pacman.d/mirrorlist");
            "#Server = http://off.example.com\nServer = http://m.example.com/$repo\n".into()
        });
        let brief: Vec<_> = got
            .iter()
            .map(|r| (r.name.as_str(), r.signed, r.setting.as_str(), r.line))
            .collect();
        assert_eq!(
            brief,
            [
                ("core", Signed::Yes, "", 3),
                ("local", Signed::No, "SigLevel = Optional", 5),
                ("never", Signed::No, "SigLevel = PackageNever", 8),
                ("database", Signed::Yes, "", 10),
            ]
        );
        assert_eq!(got[0].urls, ["http://m.example.com/$repo"]);
        assert_eq!(
            (got[1].urls[0].as_str(), got[1].login),
            ("https://example.com/$repo", true)
        );
        assert_eq!(unsigned(&["Never", "Required"]), None);
        assert_eq!(unsigned(&["TrustAll"]), Some("TrustAll"));
    }

    #[test]
    fn apk() {
        let got = parse_apk(
            "/r",
            "#x\nhttps://a.org/v3/main\n@edge http://a.org/edge/main\n",
        );
        let brief: Vec<_> = got
            .iter()
            .map(|r| (r.name.as_str(), r.urls[0].as_str(), r.line, r.plain_http))
            .collect();
        let want = [
            ("", "https://a.org/v3/main", 2, false),
            ("edge", "http://a.org/edge/main", 3, true),
        ];
        assert_eq!(brief, want);
    }
}

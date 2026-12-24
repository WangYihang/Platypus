//! The repositories of apt: a line each in *.list, a paragraph in *.sources.

use crate::item::{short, Repository, Signed};

/// A repository, and the key when it is in the file itself.
type Found = (Repository, Option<String>);

/// parse_list reads
/// "deb [arch=amd64 signed-by=/etc/apt/keyrings/a.gpg] https://a.org b main".
/// Sources, deb-src, are not installed.
pub fn parse_list(path: &str, text: &str) -> Vec<Found> {
    let mut out = Vec::new();
    for (i, line) in text.lines().enumerate() {
        let line = line.split('#').next().unwrap_or_default().trim();
        let Some(rest) = line
            .strip_prefix("deb")
            .filter(|r| r.starts_with([' ', '\t', '[']))
        else {
            continue;
        };
        let rest = rest.trim();
        let options = rest.strip_prefix('[').and_then(|r| r.split_once(']'));
        let (options, rest) = options.unwrap_or(("", rest));
        let mut repo = new(path, i + 1);
        for option in options.split_whitespace() {
            let (key, value) = option.split_once('=').unwrap_or((option, ""));
            set(&mut repo, key, value.split(','));
        }
        let (url, suites) = split_url(rest.trim());
        repo.add_url(url);
        repo.name = short(suites);
        out.push((repo, None));
    }
    out
}

/// split_url knows that the name of a CD has spaces:
/// "cdrom:[Debian 12 - amd64]/ bookworm main".
fn split_url(rest: &str) -> (&str, &str) {
    let from = match rest.starts_with("cdrom:[") {
        true => rest.find(']').unwrap_or_default(),
        false => 0,
    };
    let end = rest[from..].find(char::is_whitespace);
    rest.split_at(end.map_or(rest.len(), |e| from + e))
}

fn new(path: &str, line: usize) -> Repository {
    Repository {
        manager: "apt",
        enabled: true,
        signed: Signed::Yes,
        path: path.to_string(),
        line,
        ..Default::default()
    }
}

fn set<'a>(repo: &mut Repository, key: &str, values: impl Iterator<Item = &'a str>) {
    let key = key.to_ascii_lowercase();
    let values: Vec<&str> = values.filter(|v| !v.is_empty()).collect();
    let yes = values.first().is_some_and(|v| {
        ["yes", "true", "1", "on", "with", "enable"].contains(&v.to_ascii_lowercase().as_str())
    });
    match key.as_str() {
        "trusted" | "allow-insecure" if yes => {
            repo.signed = Signed::No;
            repo.setting = format!("{key}=yes");
        }
        "signed-by" => repo.keys = values.iter().take(20).map(|v| short(v)).collect(),
        _ => {}
    }
}

/// parse_sources reads paragraphs of "Name: value", where a line that starts
/// with a space goes on with the value.
pub fn parse_sources(path: &str, text: &str) -> Vec<Found> {
    let mut out = Vec::new();
    let mut fields: Vec<(String, String)> = Vec::new();
    let mut start = 0;
    for (i, line) in text.lines().chain([""]).enumerate() {
        if line.starts_with('#') {
            continue;
        }
        if line.trim().is_empty() {
            out.extend(paragraph(path, start, &fields));
            fields.clear();
        } else if line.starts_with([' ', '\t']) {
            if let Some((_, value)) = fields.last_mut() {
                value.push('\n');
                value.push_str(line.trim());
            }
        } else if let Some((name, value)) = line.split_once(':') {
            if fields.is_empty() {
                start = i + 1;
            }
            fields.push((name.trim().to_ascii_lowercase(), value.trim().to_string()));
        }
    }
    out
}

fn paragraph(path: &str, line: usize, fields: &[(String, String)]) -> Option<Found> {
    let field = |name: &str| {
        let found = fields.iter().rev().find(|(n, _)| n == name);
        found.map_or("", |(_, v)| v.as_str())
    };
    if !field("types").split_whitespace().any(|t| t == "deb") {
        return None;
    }
    let mut repo = new(path, line);
    repo.enabled = !["no", "false", "0", "off", "without", "disable"]
        .contains(&field("enabled").to_ascii_lowercase().as_str());
    for name in ["trusted", "allow-insecure"] {
        set(&mut repo, name, field(name).split_whitespace());
    }
    let signed_by = field("signed-by");
    let inline = signed_by.contains("-----BEGIN PGP");
    if inline {
        repo.keys = vec![short(path)];
    } else {
        let keys = signed_by.split(|c: char| c == ',' || c.is_whitespace());
        set(&mut repo, "signed-by", keys);
    }
    for url in field("uris").split_whitespace() {
        repo.add_url(url);
    }
    let names = [field("suites"), field("components")];
    let names: Vec<&str> = names.iter().flat_map(|n| n.split_whitespace()).collect();
    repo.name = short(&names.join(" "));
    // A dot stands for an empty line.
    let key = signed_by.replace("\n.\n", "\n\n");
    Some((repo, inline.then_some(key)))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn lines() {
        let text = "# deb http://old.example.com a b
deb http://deb.debian.org/debian bookworm main contrib # the mirror
deb-src http://deb.debian.org/debian bookworm main
deb [arch=amd64 signed-by=/etc/apt/keyrings/a.gpg,/etc/apt/keyrings/b.gpg] https://u:secret@a.example.com stable main
deb [ trusted=yes ] file:/srv/repo ./
deb cdrom:[Debian 12 - amd64 DVD]/ bookworm main
debug x
";
        let got = parse_list("/l", text);
        let brief: Vec<_> = got
            .iter()
            .map(|(r, _)| (r.line, r.urls[0].as_str(), r.name.as_str(), r.signed))
            .collect();
        let dvd = "cdrom:[Debian 12 - amd64 DVD]/";
        let debian = "http://deb.debian.org/debian";
        assert_eq!(
            brief,
            [
                (2, debian, "bookworm main contrib", Signed::Yes),
                (4, "https://a.example.com", "stable main", Signed::Yes),
                (5, "file:/srv/repo", "./", Signed::No),
                (6, dvd, "bookworm main", Signed::Yes),
            ]
        );
        let (first, second, local) = (&got[0].0, &got[1].0, &got[2].0);
        assert!(first.plain_http && !second.plain_http && !first.login && second.login);
        assert_eq!(
            second.keys,
            ["/etc/apt/keyrings/a.gpg", "/etc/apt/keyrings/b.gpg"]
        );
        assert_eq!(local.setting, "trusted=yes");
    }

    #[test]
    fn paragraphs() {
        let text = "# Ubuntu
Types: deb deb-src
URIs: http://archive.ubuntu.com/ubuntu/ https://u:secret@mirror.example.com/
Suites: noble noble-updates
Components: main
# a comment
  universe
Signed-By: /usr/share/keyrings/ubuntu-archive-keyring.gpg

Types: deb-src
URIs: https://src.example.com

Enabled: no
Types: deb
URIs: https://b.example.com
Suites: ./
Allow-Insecure: yes
Signed-By:
 -----BEGIN PGP PUBLIC KEY BLOCK-----
 .
 mDME
 -----END PGP PUBLIC KEY BLOCK-----";
        let got = parse_sources("/s", text);
        assert_eq!(got.len(), 2);
        let (ubuntu, b) = (&got[0].0, &got[1].0);
        assert_eq!(ubuntu.name, "noble noble-updates main universe");
        assert_eq!(
            ubuntu.urls,
            [
                "http://archive.ubuntu.com/ubuntu/",
                "https://mirror.example.com/"
            ]
        );
        assert!(ubuntu.enabled && ubuntu.plain_http && ubuntu.login);
        assert_eq!((ubuntu.line, ubuntu.signed), (2, Signed::Yes));
        assert_eq!((b.line, b.enabled, b.signed), (13, false, Signed::No));
        assert_eq!(
            (b.setting.as_str(), &b.keys[..]),
            ("allow-insecure=yes", &["/s".to_string()][..])
        );
        let key = got[1].1.as_deref().unwrap();
        assert!(key.contains("BLOCK-----\n\nmDME\n"), "{key}");
    }
}

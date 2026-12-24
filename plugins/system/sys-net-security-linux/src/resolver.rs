//! Who answers DNS questions, as the files say. Nobody is asked.

use crate::item::{Resolver, ResolverFile, Setting, Source};
use collector::text::clean;

const RESOLV_CONF: &str = "/etc/resolv.conf";
/// What systemd-resolved asks when resolv.conf names only itself.
const UPSTREAM: &str = "/run/systemd/resolve/resolv.conf";
const STUBS: &[&str] = &["127.0.0.53", "127.0.0.54"];
const RESOLVED: &str = "/etc/systemd/resolved.conf";
const RESOLVED_DIR: &str = "/etc/systemd/resolved.conf.d";
const RESOLVED_KEYS: &[&str] = &["DNS", "FallbackDNS", "Domains", "DNSSEC", "DNSOverTLS"];
const MAX_FILES: usize = 100;
const MAX_SERVERS: usize = 50;
const MAX_VALUE: usize = 256;

pub fn load(src: &mut Source) {
    let servers = resolv_conf(src, RESOLV_CONF);
    if servers.iter().any(|s| STUBS.contains(&s.as_str())) {
        resolv_conf(src, UPSTREAM);
    }
    let mut files = vec![RESOLVED.to_string()];
    let more = src.list(RESOLVED_DIR, MAX_FILES).into_iter();
    let more = more.filter(|e| e.name.ends_with(".conf"));
    files.extend(more.map(|e| format!("{RESOLVED_DIR}/{}", e.name)));
    for path in files {
        let Some(text) = text(src, &path) else {
            continue;
        };
        for (i, line) in text.lines().enumerate() {
            let Some((key, value)) = line.split_once('=') else {
                continue;
            };
            if RESOLVED_KEYS.contains(&key.trim()) {
                setting(src, key.trim(), value.trim(), &path, i + 1);
            }
        }
    }
}

/// text reads a file and says who may write to it.
fn text(src: &mut Source, path: &str) -> Option<String> {
    let st = src.file(path)?;
    let target = src.link(path);
    src.push(ResolverFile {
        path: clean(path, 1024),
        target: clean(&target.unwrap_or_default(), 1024),
        mode: st.mode,
        uid: st.uid,
    });
    src.text(path, &st)
}

fn setting(src: &mut Source, name: &str, value: &str, path: &str, line: usize) {
    src.push(Setting {
        name: name.into(),
        value: clean(value, MAX_VALUE),
        path: clean(path, 1024),
        line,
    });
}

/// resolv_conf returns the servers a file names.
fn resolv_conf(src: &mut Source, path: &'static str) -> Vec<String> {
    let mut servers = Vec::new();
    for (i, line) in text(src, path).unwrap_or_default().lines().enumerate() {
        let Some((key, value)) = line.trim().split_once(char::is_whitespace) else {
            continue;
        };
        let value = value.split(['#', ';']).next().unwrap_or_default().trim();
        match key {
            "nameserver" if servers.len() < MAX_SERVERS => {
                let address = clean(value, 128);
                servers.push(address.clone());
                src.push(Resolver {
                    address,
                    path,
                    line: i + 1,
                });
            }
            "search" | "domain" | "options" => setting(src, key, value, path, i + 1),
            _ => {}
        }
    }
    servers
}

#[cfg(test)]
mod tests {
    use crate::collect::tests::{all, in_scope};
    use crate::item::Item;
    use collector::fake::FakeHost;

    fn brief(items: Vec<Item>) -> Vec<String> {
        let line = |i: Item| match i {
            Item::Resolver(r) => format!("{} {}:{}", r.address, r.path, r.line),
            Item::ResolverFile(f) => format!("{} -> {} {:o}", f.path, f.target, f.mode),
            Item::Setting(s) => format!("{}={} {}:{}", s.name, s.value, s.path, s.line),
            other => format!("{other:?}"),
        };
        items.into_iter().map(line).collect()
    }

    #[test]
    fn a_plain_file() {
        let host = FakeHost::new(in_scope).file(
            "/etc/resolv.conf",
            "# nameserver 192.0.2.1\nnameserver 192.0.2.2 # mine\nsearch example.com lan\nnameserver\n",
        );
        let host = host.stat_as("/etc/resolv.conf", |st| st.mode = 0o666);
        assert_eq!(
            brief(all(&host)),
            [
                "/etc/resolv.conf ->  666",
                "192.0.2.2 /etc/resolv.conf:2",
                "search=example.com lan /etc/resolv.conf:3",
            ]
        );
    }

    #[test]
    fn behind_systemd_resolved() {
        let host = FakeHost::new(in_scope)
            .link("/etc/resolv.conf", "/run/systemd/resolve/stub-resolv.conf")
            .file(
                "/run/systemd/resolve/stub-resolv.conf",
                "nameserver 127.0.0.53\n",
            )
            .file("/run/systemd/resolve/resolv.conf", "nameserver 9.9.9.9\n")
            .file(
                "/etc/systemd/resolved.conf",
                "[Resolve]\n#DNS=\nDNSSEC=no\n",
            )
            .file(
                "/etc/systemd/resolved.conf.d/a.conf",
                "[Resolve]\nDNSOverTLS = yes\nCache=no\n",
            )
            .file("/etc/systemd/resolved.conf.d/a.conf.bak", "DNSSEC=yes\n");
        assert_eq!(
            brief(all(&host)),
            [
                "/etc/resolv.conf -> /run/systemd/resolve/stub-resolv.conf 644",
                "127.0.0.53 /etc/resolv.conf:1",
                "/run/systemd/resolve/resolv.conf ->  644",
                "9.9.9.9 /run/systemd/resolve/resolv.conf:1",
                "/etc/systemd/resolved.conf ->  644",
                "DNSSEC=no /etc/systemd/resolved.conf:3",
                "/etc/systemd/resolved.conf.d/a.conf ->  644",
                "DNSOverTLS=yes /etc/systemd/resolved.conf.d/a.conf:2",
            ]
        );
    }
}

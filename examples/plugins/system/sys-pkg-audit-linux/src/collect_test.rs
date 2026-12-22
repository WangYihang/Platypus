use super::*;
use crate::item::{Restart, Signed};
use crate::openpgp::{encode, tests::packet};
use collector::fake::{allowed, FakeHost};
use collector::walk::{collect, Request};

fn in_scope(path: &str) -> bool {
    allowed(include_str!("../plugin.yaml"), path)
}

/// all has the items of every page, with small pages.
fn all(host: &FakeHost) -> Vec<Item> {
    let mut out = Vec::new();
    let mut req = Request {
        max_items: 2,
        ..Default::default()
    };
    loop {
        let page = collect(host, &req, |_| Packages).unwrap();
        out.extend(page.items);
        if page.done {
            return out;
        }
        req.cursor = page.next_cursor;
    }
}

/// brief is an item in a line; the files are left out.
fn brief(items: &[Item]) -> Vec<String> {
    let line = |i: &Item| match i {
        Item::Repository(r) => Some(format!(
            "{} {} {:?} {:?}",
            r.manager, r.name, r.signed, r.urls
        )),
        Item::Key(k) => Some(format!(
            "{} key {} all={} {}",
            k.manager, k.path, k.all_repositories, k.data
        )),
        Item::Lists(l) => Some(format!(
            "{} lists {:?} {}",
            l.manager, l.repository, l.refreshed_unix
        )),
        Item::Automatic(a) => Some(format!("{}: {}", a.name, a.value)),
        Item::Warning(w) => Some(format!("{} {}: {}", w.code, w.path, w.message)),
        Item::Count(c) => Some(format!("{} {}", c.name, c.value)),
        Item::File(_) | Item::Restart(_) => None,
    };
    items.iter().filter_map(line).collect()
}

#[test]
fn an_empty_host_has_nothing_to_say() {
    let restart = Restart {
        required: false,
        running: "6.1.0-1-amd64".into(),
        installed: Vec::new(),
    };
    let host = FakeHost::new(in_scope).file("/proc/sys/kernel/osrelease", "6.1.0-1-amd64\n");
    assert_eq!(all(&host), [Item::Restart(restart)]);
}

#[test]
fn a_debian() {
    let (own, vendor) = (packet(6, b"own"), packet(6, b"vendor"));
    let host = FakeHost::new(in_scope)
        .file("/proc/sys/kernel/osrelease", "6.1.0-1-amd64\n")
        .file("/etc/apt/sources.list", "deb http://deb.debian.org/debian bookworm main\n")
        .file(
            "/etc/apt/sources.list.d/vendor.list",
            "deb [signed-by=/usr/share/keyrings/vendor.gpg] https://u:secret@v.example.com stable main
deb [signed-by=/root/key.gpg trusted=yes] https://x.example.com stable main\n",
        )
        .file("/etc/apt/sources.list.d/old.list.save", "deb http://old.example.com a b\n")
        .bytes("/etc/apt/trusted.gpg.d/debian.gpg", &own)
        .bytes("/usr/share/keyrings/vendor.gpg", &vendor)
        .bytes("/usr/share/keyrings/unused.gpg", &vendor)
        .file("/root/key.gpg", "x")
        .file("/var/lib/apt/lists/partial/x", "")
        .link(
            "/etc/systemd/system/timers.target.wants/apt-daily.timer",
            "/lib/systemd/system/apt-daily.timer",
        )
        .link("/etc/systemd/system/timers.target.wants/fstrim.timer", "/x")
        .file("/run/reboot-required", "*** System restart required ***\n")
        .file("/lib/modules/6.1.0-2-amd64/modules.dep", "x")
        .file("/lib/modules/6.1.0-0-amd64/kernel/x", "x")
        .stat_as("/etc/apt/sources.list", |st| st.mode = 0o666);
    let items = all(&host);
    assert_eq!(
        brief(&items),
        [
            r#"apt bookworm main Yes ["http://deb.debian.org/debian"]"#.to_string(),
            r#"apt stable main Yes ["https://v.example.com"]"#.into(),
            r#"apt stable main No ["https://x.example.com"]"#.into(),
            format!(
                "apt key /etc/apt/trusted.gpg.d/debian.gpg all=true {}",
                encode(&own)
            ),
            "out_of_scope /root/key.gpg: outside the plugin's read scope, not read".into(),
            format!(
                "apt key /usr/share/keyrings/vendor.gpg all=false {}",
                encode(&vendor)
            ),
            "apt-daily.timer: enabled".into(),
            "apt lists \"\" 0".into(),
        ]
    );
    let restart = Restart {
        required: true,
        running: "6.1.0-1-amd64".into(),
        installed: vec!["6.1.0-2-amd64".into()],
    };
    assert_eq!(items.last(), Some(&Item::Restart(restart)));
    let writable = |i: &&Item| matches!(i, Item::File(f) if f.mode & 0o002 != 0);
    let writable: Vec<_> = items
        .iter()
        .filter(writable)
        .map(|i| Packages::place(i).0)
        .collect();
    assert_eq!(writable, ["/etc/apt/sources.list"]);
    assert!(!serde_json::to_string(&items).unwrap().contains("secret"));
}

#[test]
fn the_others() {
    let trusted = "2AC0A42EFB0B5CBC7A0402ED4DC95B6D7BE9892E:4:\nnothing\n";
    let host = FakeHost::new(in_scope)
        .file("/proc/sys/kernel/osrelease", "6.1\n")
        .file("/etc/dnf/dnf.conf", "[main]\nassumeyes=1\n")
        .file(
            "/usr/share/dnf5/libdnf.conf.d/20-fedora.conf",
            "[main]\npkg_gpgcheck=True\n",
        )
        .file(
            "/etc/yum.repos.d/a.repo",
            "[a]\nbaseurl=https://a.org/\n[b]\ngpgcheck=0\nbaseurl=b\n",
        )
        .file("/etc/dnf/repos.override.d/99-x.repo", "[a]\nenabled=0\n")
        .file(
            "/var/cache/libdnf5/a-522ed8e2b2f761ff/repodata/repomd.xml",
            "x",
        )
        .file(
            "/etc/zypp/repos.d/oss.repo",
            "[oss]\nbaseurl=http://s.org/\n",
        )
        .file("/var/cache/zypp/raw/oss/repodata/repomd.xml", "x")
        .file(
            "/etc/pacman.conf",
            "[core]\nInclude = /etc/pacman.d/mirrorlist\nInclude = /root/x\n",
        )
        .file("/etc/pacman.d/mirrorlist", "Server = https://m.org/$repo\n")
        .file("/usr/share/pacman/keyrings/archlinux-trusted", trusted)
        .file("/etc/apk/repositories", "https://alpine.org/main\n")
        .file(
            "/etc/apk/keys/a@b.rsa.pub",
            "-----BEGIN PUBLIC KEY-----\nMIIB\nIjAN\n-----END PUBLIC KEY-----\n",
        )
        .file("/var/cache/apk/APKINDEX.1.tar.gz", "x")
        .file(
            "/etc/dnf/automatic.conf",
            "[commands]\napply_updates = no\n[email]\nemail_to = root\n",
        );
    assert_eq!(
        brief(&all(&host)),
        [
            "not_read /etc/dnf/repos.override.d: not read: it changes settings of the repositories below",
            r#"apk  Yes ["https://alpine.org/main"]"#,
            "out_of_scope /root/x: outside the plugin's read scope, not read",
            r#"pacman core Yes ["https://m.org/$repo"]"#,
            r#"dnf a Yes ["https://a.org/"]"#,
            r#"dnf b No ["b"]"#,
            r#"zypper oss Yes ["http://s.org/"]"#,
            "apk key /etc/apk/keys/a@b.rsa.pub all=true MIIBIjAN",
            "pacman key /usr/share/pacman/keyrings/archlinux-trusted all=true 2AC0A42EFB0B5CBC7A0402ED4DC95B6D7BE9892E",
            "apply_updates: no",
            r#"dnf lists "a" 0"#,
            r#"zypper lists "oss" 0"#,
            r#"apk lists "" 0"#,
        ]
    );
}

#[test]
fn a_key_in_the_file_itself() {
    let armor = encode(&packet(6, b"own"));
    let text = format!(
        "Types: deb\nURIs: https://a.org\nSuites: ./\nSigned-By:\n -----BEGIN PGP PUBLIC KEY BLOCK-----\n .\n {armor}\n -----END PGP PUBLIC KEY BLOCK-----\n"
    );
    let host = FakeHost::new(in_scope).file("/etc/apt/sources.list.d/a.sources", &text);
    let items = all(&host);
    let keys = items
        .iter()
        .filter(|i| matches!(i, Item::Key(k) if k.data == armor));
    assert_eq!(keys.count(), 1);
    let signed = |i: &Item| matches!(i, Item::Repository(r) if r.signed == Signed::Yes);
    assert!(items.iter().any(signed));
}

#[test]
fn a_long_list_is_counted() {
    let text = "deb http://a.org b c\n".repeat(MAX_REPOSITORIES + 7);
    let host = FakeHost::new(in_scope).file("/etc/apt/sources.list", &text);
    let page = collect(&host, &Request::default(), |_| Packages).unwrap();
    assert!(!page.done);
    let left = |i: &Item| matches!(i, Item::Count(c) if c.value == 7);
    assert!(page.items.iter().any(left));
}

#[test]
fn passwords_and_private_keys_are_out_of_scope() {
    for path in [
        "/etc/apt/auth.conf",
        "/etc/apt/auth.conf.d/a.conf",
        "/etc/zypp/credentials.d/SCC",
        "/etc/pacman.d/gnupg/private-keys-v1.d/a.key",
        "/etc/pacman.d/gnupg/pubring.gpg",
        "/etc/apk/keys/a.rsa",
        "/etc/dnf/vars/token",
        "/lib/modules/6.1/kernel/a.ko",
        "/etc/shadow",
        "/root/.gnupg/secring.gpg",
    ] {
        assert!(!in_scope(path), "{path}");
    }
}

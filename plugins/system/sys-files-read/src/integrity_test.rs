use super::*;
use collector::fake::FakeHost;

fn entry(path: &str) -> Entry {
    Entry {
        path: path.into(),
        content: true,
        ..Default::default()
    }
}

fn hashed(host: &FakeHost, entries: Vec<Entry>) -> Vec<File> {
    let mut req = HashRequest {
        entries,
        ..Default::default()
    };
    let mut out = Vec::new();
    loop {
        let got = hash_files(host, &req).unwrap();
        assert_eq!(got.stopped, "");
        out.extend(got.items);
        if got.done {
            return out;
        }
        req.cursor = got.next_cursor;
    }
}

fn paths(files: &[File]) -> Vec<(&str, &str)> {
    files.iter().map(|f| (f.path.as_str(), f.kind)).collect()
}

const HELLO: &str = "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824";

#[test]
fn files_directories_and_what_is_missing() {
    let host = FakeHost::new(|_| true)
        .file("/etc/sudoers", "hello")
        .file("/etc/pam.d/su", "x")
        .file("/etc/pam.d/su.dpkg-old", "x")
        .file("/etc/pam.d/sub/deep", "x")
        .file("/etc/cron.daily/a", "x")
        .file("/etc/cron.hourly/b", "");
    let mut pam = entry("/etc/pam.d");
    pam.exclude = vec!["*.dpkg-*".into(), "/etc/pam.d/sub".into()];
    let list = || {
        vec![
            entry("/etc/ld.so.preload"),
            entry("/etc/sudoers"),
            pam.clone(),
            entry("/etc/cron.*"),
            entry("/etc/sudoers"),
        ]
    };
    let got = hashed(&host, list());
    let want = [
        ("/etc/ld.so.preload", "missing"),
        ("/etc/sudoers", "file"),
        ("/etc/pam.d", "dir"),
        ("/etc/pam.d/su", "file"),
        ("/etc/cron.daily", "dir"),
        ("/etc/cron.daily/a", "file"),
        ("/etc/cron.hourly", "dir"),
        ("/etc/cron.hourly/b", "file"),
    ];
    assert_eq!(paths(&got), want);
    assert_eq!((got[1].sha256.as_str(), got[1].size), (HELLO, 5));
    assert_eq!((got[1].uid, got[1].mode), (Some(0), 0o644));
    assert!(got[7].sha256.starts_with("e3b0c442"), "an empty file");
    assert!(got.iter().all(|f| f.content.is_none()));
}

#[test]
fn a_link_is_followed_when_it_is_named_or_stays_in_etc() {
    let host = FakeHost::new(|_| true)
        .file("/etc/authselect/system-auth", "hello")
        .file("/usr/lib/x.service", "hello")
        .file("/etc/shadow", "root:*:1::::::")
        .link("/etc/pam.d/system-auth", "/etc/authselect/system-auth")
        .link("/etc/systemd/system/x.service", "/usr/lib/x.service")
        .link("/etc/a", "/etc/b")
        .link("/etc/b", "/etc/a")
        .link("/etc/named", "/usr/lib/x.service")
        .link("/etc/harmless", "/etc/shadow");
    let list = [
        "/etc/pam.d",
        "/etc/systemd/system",
        "/etc/a",
        "/etc/named",
        "/etc/harmless",
    ];
    let got = hashed(&host, list.map(entry).to_vec());
    let of = |path: &str| got.iter().find(|f| f.path == path).unwrap();
    assert_eq!(of("/etc/pam.d/system-auth").sha256, HELLO);
    assert_eq!(of("/etc/pam.d/system-auth").kind, "link");
    assert_eq!(of("/etc/systemd/system/x.service").sha256, "");
    assert_eq!(
        of("/etc/systemd/system/x.service").target,
        "/usr/lib/x.service"
    );
    assert_eq!(of("/etc/a").target, "/etc/b");
    assert_eq!(of("/etc/named").sha256, HELLO);
    assert_eq!(of("/etc/harmless").private, "password file");
}

#[test]
fn content_of_secrets_stays_on_the_host() {
    let key = "-----BEGIN OPENSSH PRIVATE KEY-----\nabc\n";
    let big = "x".repeat(MAX_CONTENT + 1);
    let host = FakeHost::new(|_| true)
        .file("/etc/hosts", "hello")
        .file("/etc/shadow-", "root:!:1::::::")
        .file("/srv/settings", key)
        .file("/srv/big", &big);
    let req = ContentRequest {
        paths: [
            "/etc/hosts",
            "/etc/shadow-",
            "/srv/settings",
            "/srv/big",
            "/gone",
        ]
        .map(String::from)
        .to_vec(),
        max_bytes: 0,
    };
    let got = file_contents(&host, &req);
    assert!(got.done);
    let contents: Vec<_> = got.items.iter().map(|f| f.content.as_deref()).collect();
    assert_eq!(contents, [Some("aGVsbG8="), None, None, None, None]);
    let private: Vec<_> = got.items.iter().map(|f| f.private).collect();
    assert_eq!(private, ["", "password file", "private key", "", ""]);
    assert_eq!(got.items[4].kind, "missing");
    let said = serde_json::to_string(&got).unwrap();
    assert!(!said.contains("OPENSSH") && !said.contains("root:"));
}

#[test]
fn owner_and_mode_only_opens_nothing() {
    let host = FakeHost::new(|_| true).file("/var/log/app.log", "hello");
    let mut e = entry("/var/log/app.log");
    e.content = false;
    let got = hashed(&host, vec![e]);
    assert_eq!((got[0].sha256.as_str(), got[0].size), ("", 5));
    assert!(host.opened.borrow().is_empty());
}

#[test]
fn what_cannot_be_read_is_said_and_not_missing() {
    let host = FakeHost::new(|_| true)
        .file("/etc/sudoers", "x")
        .file("/etc/audit/rules", "x")
        .error("/etc/sudoers", HostError::PermissionDenied)
        .error("/etc/audit", HostError::PermissionDenied);
    let got = hashed(&host, vec![entry("/etc/sudoers"), entry("/etc/audit")]);
    let errors: Vec<_> = got.iter().map(|f| (f.kind, f.error.as_str())).collect();
    assert_eq!(errors, [("", "permission denied"); 2]);
}

#[test]
fn pages_go_on_where_the_last_ended_and_limits_are_named() {
    let mut host = FakeHost::new(|_| true);
    for i in 0..MAX_FILES + 5 {
        host = host.file(&format!("/etc/many/{i:05}"), "x");
    }
    let mut req = HashRequest {
        entries: vec![entry("/etc/many")],
        max_bytes: 100_000,
        ..Default::default()
    };
    let (mut all, mut pages) = (Vec::new(), 0);
    let stopped = loop {
        let got = hash_files(&host, &req).unwrap();
        all.extend(got.items.into_iter().map(|f| f.path));
        pages += 1;
        if got.done {
            break got.stopped;
        }
        req.cursor = got.next_cursor;
    };
    assert_eq!(
        (all.len(), stopped.as_str()),
        (MAX_FILES, "more than 2000 files")
    );
    assert!(pages > 2 && all.is_sorted(), "{pages} pages");
    all.dedup();
    assert_eq!(all.len(), MAX_FILES);
}

/// The server has the same table: internal/hostfacts/fileintegrity/covers_test.go.
#[test]
fn covers() {
    for (pattern, exclude, path, want) in [
        ("/etc/pam.d", "", "/etc/pam.d", true),
        ("/etc/pam.d", "", "/etc/pam.d/a/b", true),
        ("/etc/pam.d", "", "/etc/pam.dx", false),
        ("/etc/pam.d", "", "/etc", false),
        ("/etc/cron.*", "", "/etc/cron.d/x", true),
        ("/etc/cron.*", "", "/etc/x/cron.d", false),
        ("/etc/pam.d", "*.bak", "/etc/pam.d/su.bak", false),
        ("/etc/pam.d", "old", "/etc/pam.d/old/su", false),
        ("/etc/pam.d", "/etc/pam.d/o*", "/etc/pam.d/old/su", false),
        ("/etc/pam.d", "etc", "/etc/pam.d/su", true),
    ] {
        let e = Entry {
            path: pattern.into(),
            exclude: vec![exclude.into()],
            content: true,
        };
        assert_eq!(e.covers(path), want, "{pattern} -{exclude} {path}");
    }
}

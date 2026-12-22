use super::*;
use crate::item::Repository;
use collector::fake::{allowed, FakeHost};
use collector::host::Stat;

const A: &str = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";
const B: &str = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb";
const PASSWD: &str = "root:x:0:0::/root:/bin/sh\nann:x:7:7::/home/ann:/bin/sh\n\
    git:x:8:8::/srv/git:/bin/sh\npg:x:9:9::/var/lib/pg:/bin/sh\nnet:x:10:10::/:/sbin/nologin\n";
const MOUNTS: &str = "/proc/self/mountinfo";

fn host() -> FakeHost {
    let in_scope = |p: &str| allowed(include_str!("../../plugin.yaml"), p);
    FakeHost::new(in_scope)
        .file("/etc/passwd", PASSWD)
        .file(MOUNTS, "1 0 0:1 / / rw - ext4 /dev/sda rw\n")
}

/// repo adds the least git takes for a repository.
fn repo(host: FakeHost, git: &str, branch: &str) -> FakeHost {
    host.file(
        &format!("{git}/HEAD"),
        &format!("ref: refs/heads/{branch}\n"),
    )
    .file(&format!("{git}/objects/pack/p"), "x")
    .file(&format!("{git}/refs/heads/{branch}"), &format!("{A}\n"))
}

/// Files the collector may open, by the end of the path.
fn may_open(path: &str) -> bool {
    let names = ["/HEAD", "/config", "/packed-refs", "/gitdir", "/.git"];
    ["/etc/passwd", MOUNTS].contains(&path)
        || names.iter().any(|n| path.ends_with(n))
        || path.contains("/refs/")
}

fn all(host: &FakeHost, max_items: usize) -> (Vec<Repository>, Vec<String>) {
    let (mut repos, mut notes) = (Vec::new(), Vec::new());
    let mut cursor = String::new();
    for _ in 0..1000 {
        let req = Request {
            cursor,
            max_items,
            max_bytes: 0,
        };
        let got = collect(host, &req).unwrap();
        for item in got.items {
            match item {
                Item::Repository(r) => repos.push(*r),
                Item::Warning(w) => notes.push(format!("{} {}", w.code, w.path)),
                Item::Count(_) => {}
            }
        }
        if got.done {
            let opened = host.opened.borrow();
            let wrong: Vec<_> = opened.iter().filter(|p| !may_open(p)).collect();
            assert!(wrong.is_empty(), "opened {wrong:?}");
            return (repos, notes);
        }
        cursor = got.next_cursor;
    }
    panic!("not done");
}

fn paths(repos: &[Repository]) -> Vec<&str> {
    repos.iter().map(|r| r.path.as_str()).collect()
}

const HOME_NOTE: &str = "home_not_searched /var/lib/pg";

#[test]
fn reads_a_repository() {
    let git = "/home/ann/src/shop/.git";
    let host = repo(host(), git, "fix/a")
        .file(
            &format!("{git}/config"),
            "[remote \"origin\"]\nurl = https://ann:pw@h/shop.git\n\
             [branch \"fix/a\"]\nremote = origin\nmerge = refs/heads/fix/a\n[core]\nhooksPath = /x\n",
        )
        .file(
            &format!("{git}/packed-refs"),
            &format!("# pack-refs\n{A} refs/remotes/origin/fix/a\n{B} refs/heads/fix/a\n"),
        )
        .file(&format!("{git}/MERGE_HEAD"), B)
        .file(&format!("{git}/shallow"), B)
        .file(&format!("{git}/hooks/pre-commit"), "x")
        .stat_as(&format!("{git}/hooks/pre-commit"), |st| st.mode = 0o755)
        .file(&format!("{git}/logs/HEAD"), "secret")
        .stat_as(&format!("{git}/logs/HEAD"), |st| st.mtime_unix = 42)
        .file("/home/ann/src/shop/.gitmodules", "x")
        .file("/home/ann/src/shop/lib/.git/HEAD", "x")
        .file("/home/ann/src/shop/main.c", "secret")
        .stat_as(git, |st| {
            (st.is_dir, st.uid, st.mode) = (true, Some(7), 0o777)
        });
    let (repos, notes) = all(&host, 100);
    assert_eq!(notes, [HOME_NOTE]);
    let want = Repository {
        kind: "normal",
        path: "/home/ann/src/shop".into(),
        user: "ann".into(),
        owner: "ann".into(),
        uid: Some(7),
        mode: 0o777,
        branch: "fix/a".into(),
        commit: A.into(),
        upstream: "origin/fix/a".into(),
        in_sync: Some(true),
        state: "merge",
        remotes: vec![crate::item::Remote {
            name: "origin".into(),
            url: "https://h/shop.git".into(),
            credential: true,
        }],
        flags: vec![
            "shallow",
            "submodules",
            "hooks",
            "runs_programs",
            "writable_by_others",
        ],
        changed_unix: Some(42),
        ..Default::default()
    };
    assert_eq!(repos, [want]);

    // A closed home keeps the others out.
    let host = host.stat_as("/home/ann", |st| st.mode = 0o700);
    let flags = &all(&host, 100).0[0].flags;
    assert!(!flags.contains(&"writable_by_others"), "{flags:?}");
}

#[test]
fn finds_every_kind_once() {
    let mut host = repo(host(), "/srv/git/a.git", "main");
    for dir in [
        "/root",
        "/opt/x/y",
        "/var/www/site",
        "/srv/git/b",
        "/home/ann/.dotfiles",
        "/home/ann/.cache/no",
        "/home/ann/js/node_modules/no",
        "/home/ann/1/2/3/4/5/yes",
        "/home/ann/1/2/3/4/5/6/no",
    ] {
        host = repo(host, &format!("{dir}/.git"), "main");
    }
    let tree = "/opt/x/y/.git/worktrees/w";
    let host = host
        .file("/opt/w/.git", &format!("gitdir: {tree}\n"))
        .file(&format!("{tree}/HEAD"), B)
        .file(&format!("{tree}/gitdir"), "/opt/w/.git\n");
    let (repos, notes) = all(&host, 100);
    let want = [
        "/home/ann/.dotfiles",
        "/home/ann/1/2/3/4/5/yes",
        "/opt/w",
        "/opt/x/y",
        "/root",
        "/srv/git/a.git",
        "/srv/git/b",
        "/var/www/site",
    ];
    assert_eq!((paths(&repos), notes.len()), (want.to_vec(), 1));
    assert_eq!(repos[5].kind, "bare");
    assert_eq!(repos[5].user, "git");
    let w = &repos[2];
    assert_eq!(
        (
            w.kind,
            w.main.as_str(),
            w.commit.as_str(),
            w.branch.as_str()
        ),
        ("worktree", "/opt/x/y", B, "")
    );
    // Small pages give the same.
    assert_eq!(all(&host, 1).0, repos);
}

/// A user cannot have a file of somebody else read or shown.
#[test]
fn links_and_wrong_files_show_nothing() {
    let host = host()
        .file("/root/token", A)
        .file("/root/config", "[remote \"r\"]\nurl = https://root:pw@h/\n");
    let host = repo(host, "/home/ann/a/.git", "main")
        .link("/home/ann/a/.git/refs/heads/x", "/root/token")
        .link("/home/ann/a/.git/config", "/root/config")
        .file("/home/ann/a/.git/HEAD", "ref: refs/heads/x");
    let host = repo(host, "/home/ann/b/.git", "main")
        .file("/home/ann/b/.git/HEAD", "ref: refs/../../../../root/token");
    let host = repo(host, "/home/ann/c/.git", "main").link("/home/ann/c/.git/HEAD", "/root/token");
    let host = repo(host, "/home/ann/d/.git", "main").file("/home/ann/d/.git/HEAD", "my secret");
    let host = repo(host, "/home/ann/f/.git", "main").file("/home/ann/f/.git/HEAD", "");
    let host = host
        .file("/home/ann/e/.git", "gitdir: /root/r/.git/worktrees/w")
        .file("/root/r/.git/worktrees/w/gitdir", "/root/w/.git")
        .file("/root/r/.git/worktrees/w/HEAD", A)
        .link("/home/ann/g", "/root");
    let (repos, notes) = all(&host, 100);
    assert_eq!(paths(&repos), ["/home/ann/a"]);
    assert_eq!((repos[0].commit.as_str(), repos[0].remotes.len()), ("", 0));
    assert_eq!(
        notes[1..],
        [
            "link /home/ann/a/.git/config",
            "link /home/ann/a/.git/refs/heads/x",
            "link /home/ann/c/.git/HEAD",
            "git_dir_elsewhere /home/ann/e",
        ]
    );
    assert!(!host.opened.borrow().contains("/root/token"));
}

#[test]
fn leaves_the_network_alone() {
    let nfs = "2 1 0:2 / /home/ann/nas rw - nfs4 nas:/ rw\n3 1 0:3 / /srv rw - cifs //n/s rw\n";
    let host = [
        "/home/ann/nas/a/.git",
        "/srv/a/.git",
        "/srv/git/b/.git",
        "/opt/a/.git",
    ]
    .iter()
    .fold(host(), |h, git| repo(h, git, "main"))
    .file(MOUNTS, nfs)
    .stat_as("/opt", |st| {
        *st = Stat {
            is_dir: true,
            mode: 0o755,
            ..Default::default()
        }
    });
    let (repos, notes) = all(&host, 100);
    assert_eq!(paths(&repos), ["/opt/a"]);
    assert_eq!(notes[1..], ["network /home/ann/nas", "network /srv"]);

    let host = host.error(MOUNTS, HostError::PermissionDenied);
    let (repos, notes) = all(&host, 100);
    assert_eq!(
        (repos.len(), notes[0].as_str()),
        (0, "mounts /proc/self/mountinfo")
    );
}

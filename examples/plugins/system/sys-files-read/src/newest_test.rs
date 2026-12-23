use super::*;
use collector::fake::FakeHost;

/// A FakeHost, whose listings show links as agents since #566 or before do.
struct Fake {
    host: FakeHost,
    old_agent: bool,
}

impl Files for Fake {
    fn list(
        &self,
        dir: &str,
        max: usize,
        visit: &mut dyn FnMut(ListEntryFull),
    ) -> Result<bool, HostError> {
        let (entries, more) = self.host.list(dir.trim_end_matches('/'), max)?;
        for e in entries {
            let link = self.host.links.contains_key(&join_child(dir, &e.name));
            visit(ListEntryFull {
                is_dir: e.stat.is_dir,
                size: e.stat.size as i64,
                mtime_unix: e.stat.mtime_unix,
                mode: Some(e.stat.mode),
                is_link: (!self.old_agent).then_some(link),
                name: e.name,
                link_target: String::new(),
            });
        }
        Ok(more)
    }

    fn stat(&self, path: &str) -> Result<StatRespFull, HostError> {
        let st = self.host.stat(path)?;
        Ok(StatRespFull {
            is_dir: st.is_dir,
            size: st.size as i64,
            mtime_unix: st.mtime_unix,
            ..Default::default()
        })
    }

    fn host(&self) -> &dyn Host {
        &self.host
    }
}

fn fake(host: FakeHost) -> Fake {
    Fake {
        host,
        old_agent: false,
    }
}

/// host has files with this size and time, and directories (ending in /).
fn host(files: &[(&str, u64, i64)]) -> FakeHost {
    let mut host = FakeHost::new(|_| true);
    for (path, size, mtime) in files {
        host =
            host.file(path.trim_end_matches('/'), "")
                .stat_as(path.trim_end_matches('/'), |st| {
                    (st.size, st.mtime_unix) = (*size, *mtime);
                    st.is_dir = path.ends_with('/');
                });
    }
    host
}

fn check(files: &Fake, path: &str) -> Checked {
    let req = Request {
        checks: vec![Wanted { path: path.into() }],
        ..Default::default()
    };
    let mut got = newest_files(files, &req).unwrap();
    assert!(got.done && got.items.len() == 1);
    assert!(files.host.opened.borrow().is_empty(), "a file was opened");
    got.items.remove(0)
}

fn names(c: &Checked) -> Vec<&str> {
    c.files.iter().map(|f| f.path.as_str()).collect()
}

#[test]
fn the_newest_and_five_before_it() {
    let days: Vec<(String, u64, i64)> = (1..=9)
        .map(|d| (format!("/backup/db/d{d}.gz"), 100 + d as u64, d * 86_400))
        .collect();
    let mut all: Vec<_> = days.iter().map(|(p, s, t)| (p.as_str(), *s, *t)).collect();
    all.extend([
        ("/backup/db/.d10.gz.tmp", 1, 900_000),
        ("/backup/db/x.log", 1, 900_000),
    ]);
    let files = fake(host(&all));
    let got = check(&files, "/backup/db/*.gz");
    assert_eq!(
        (got.status, got.matched, got.is_dir),
        (Status::Ok, 9, false)
    );
    let want = File {
        path: "/backup/db/d9.gz".into(),
        size: 109,
        mtime_unix: 9 * 86_400,
    };
    assert_eq!(got.files[0], want);
    assert_eq!(names(&got)[5], "/backup/db/d4.gz");
    assert_eq!(got.files.len(), 6);
    assert_eq!(
        check(&files, "/backup/db/*").matched,
        10,
        "without the hidden one"
    );
    assert_eq!(check(&files, "/backup/db/.*").matched, 1);
    let one = check(&files, "/backup/db/d3.gz");
    assert_eq!((names(&one), one.matched), (vec!["/backup/db/d3.gz"], 1));
}

#[test]
fn patterns_in_directories() {
    let files = fake(host(&[
        ("/b/2026-01/db/a.gz", 1, 10),
        ("/b/2026-02/db/a.gz", 2, 20),
        ("/b/2026-02/other/a.gz", 2, 30),
        ("/b/2026-03/x", 3, 40),
        ("/b/note", 3, 50),
    ]));
    let got = check(&files, "/b/2026-*/db/*.gz");
    assert_eq!(names(&got), ["/b/2026-02/db/a.gz", "/b/2026-01/db/a.gz"]);
    assert_eq!(got.status, Status::Ok, "one month without db is no problem");
    assert_eq!(check(&files, "/*/2026-0?/db/a.gz").matched, 2);
}

#[test]
fn directories_count_when_no_file_matches() {
    let files = fake(host(&[
        ("/b/day1/", 4096, 10),
        ("/b/day2/", 4096, 20),
        ("/c/dir/", 4096, 30),
        ("/c/file", 7, 5),
    ]));
    let got = check(&files, "/b/day*");
    assert_eq!((got.is_dir, got.matched), (true, 2));
    assert_eq!((names(&got)[0], got.files[0].size), ("/b/day2", 0));
    let got = check(&files, "/b/day1/");
    assert_eq!((got.is_dir, got.files[0].mtime_unix), (true, 10));
    let got = check(&files, "/c/*");
    assert_eq!((got.is_dir, names(&got)), (false, vec!["/c/file"]));
}

#[test]
fn links_count_once_or_are_followed_by_name() {
    for old_agent in [false, true] {
        let host = host(&[
            ("/b/db-1.gz", 5, 10),
            ("/b/open.gz", 5, 5),
            ("/m/x.gz", 6, 60),
        ])
        .stat_as("/b/open.gz", |st| st.mode = 0o777)
        .link("/b/latest.gz", "/b/db-1.gz")
        .link("/d/disk", "/m");
        let files = Fake {
            old_agent,
            ..fake(host)
        };
        let got = check(&files, "/b/*.gz");
        assert_eq!(names(&got), ["/b/db-1.gz", "/b/open.gz"]);
        assert_eq!((got.matched, got.links), (2, 1));
        let got = check(&files, "/b/latest.gz");
        assert_eq!((names(&got), got.files[0].size), (vec!["/b/latest.gz"], 5));
        let got = check(&files, "/d/*/x.gz");
        assert_eq!((got.matched, got.links, got.status), (0, 1, Status::Ok));
        assert_eq!(names(&check(&files, "/d/disk/*")), ["/d/disk/x.gz"]);
    }
}

#[test]
fn what_is_not_there_or_not_read() {
    let files = fake(
        host(&[
            ("/b/a.gz", 1, 10),
            ("/s/open/a.gz", 1, 10),
            ("/s/shut/a.gz", 1, 90),
        ])
        .error("/s/shut", HostError::PermissionDenied)
        .error("/k/a", HostError::Other("i/o error".into())),
    );
    for (path, status, message) in [
        ("/b/*.zip", Status::Ok, ""),
        ("/b/b.gz", Status::Ok, ""),
        ("/b/*/x", Status::Ok, ""),
        ("/no/*.gz", Status::Missing, "/no"),
        ("/no/a.gz", Status::Missing, "/no"),
        ("/no/*/a.gz", Status::Missing, "/no"),
        ("/s/*/no/*.gz", Status::Missing, "/s/open/no"),
        (
            "/s/shut/*",
            Status::Unreadable,
            "/s/shut: permission denied",
        ),
        ("/k/a", Status::Unreadable, "/k/a: i/o error"),
        ("b/*.gz", Status::Invalid, "not an absolute path"),
        ("/b/../s/*", Status::Invalid, "not an absolute path"),
        ("/", Status::Invalid, "not an absolute path"),
        ("", Status::Invalid, "not an absolute path"),
    ] {
        let got = check(&files, path);
        assert_eq!(
            (got.status, got.message.as_str()),
            (status, message),
            "{path}"
        );
        assert_eq!((got.matched, got.files.len()), (0, 0), "{path}");
    }
    // The newest may be in what could not be read.
    let got = check(&files, "/s/*/*.gz");
    assert_eq!(
        (got.status, names(&got)),
        (Status::Unreadable, vec!["/s/open/a.gz"])
    );
}

#[test]
fn over_a_limit_nothing_is_said_about_files() {
    let paths: Vec<String> = (0..=MAX_DIRS).map(|i| format!("/b/{i}/a")).collect();
    let all: Vec<_> = paths.iter().map(|p| (p.as_str(), 1, 1)).collect();
    let got = check(&fake(host(&all[..MAX_DIRS])), "/b/*/*");
    assert_eq!((got.status, got.matched), (Status::Ok, MAX_DIRS));
    let got = check(&fake(host(&all)), "/b/*/*");
    assert_eq!((got.status, got.matched), (Status::TooMany, 0));
    assert_eq!(got.message, "more than 100 directories");
}

#[test]
fn checks_are_answered_in_order_over_pages() {
    let long = "x".repeat(200);
    let paths: Vec<String> = (0..60).map(|i| format!("/b/{}/{long}{i}", i / 6)).collect();
    let all: Vec<_> = paths.iter().map(|p| (p.as_str(), 1, 1)).collect();
    let files = fake(host(&all));
    let wanted: Vec<String> = (0..10).map(|i| format!("/b/{i}/*")).collect();
    let mut req = Request {
        checks: wanted.iter().map(|p| Wanted { path: p.clone() }).collect(),
        max_bytes: 1,
        ..Default::default()
    };
    let (mut got, mut pages) = (Vec::new(), 0);
    loop {
        let page = newest_files(&files, &req).unwrap();
        pages += 1;
        got.extend(page.items.into_iter().map(|c| (c.path, c.matched)));
        if page.done {
            break;
        }
        req.cursor = page.next_cursor;
    }
    let want: Vec<_> = wanted.into_iter().map(|p| (p, 6)).collect();
    assert_eq!(got, want);
    assert!(pages > 1);
    req.cursor = "x".into();
    assert!(newest_files(&files, &req).is_err());
}

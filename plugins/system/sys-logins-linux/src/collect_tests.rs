//! collect_auth_events on a fake host.

use crate::collect::{collect, Request};
use crate::event::{Event, Kind};
use crate::fake_host::{entry, FakeHost};
use crate::host::HostError;
use crate::page::Reply;
use crate::time::tests::{tzif, NEW_YORK};
use crate::utmp::tests::{encode, Sample, LOGIN};
use crate::utmp::LAYOUTS;
use std::collections::BTreeSet;
use std::io::Write;

/// 2026-01-03T12:00:00Z
const NOW: i64 = 1_767_441_600;
const DAY: i64 = 86_400;

fn request(sources: &[&str]) -> Request {
    Request {
        sources: sources.iter().map(|s| s.to_string()).collect(),
        now: NOW,
        ..Default::default()
    }
}

fn since(mut req: Request, source: &str, secs: i64) -> Request {
    req.since.insert(source.into(), secs);
    req
}

/// All pages, and every event of them in order.
struct All {
    pages: Vec<Reply>,
    events: Vec<Event>,
}

impl All {
    fn errors(&self) -> Vec<&str> {
        let all = self.pages.iter().flat_map(|p| &p.errors);
        all.map(String::as_str).collect()
    }

    fn status(&self, path: &str) -> (bool, &str) {
        let mut all = self.pages.iter().flat_map(|p| &p.sources_status);
        let last = all.rfind(|s| s.path == path).expect("a status");
        (last.available, &last.reason)
    }

    /// covers_from_ts of the only status of path.
    fn covers(&self, path: &str) -> Option<i64> {
        let all = self.pages.iter().flat_map(|p| &p.sources_status);
        let all: Vec<_> = all.filter(|s| s.path == path).collect();
        assert_eq!(all.len(), 1, "{all:?}");
        all[0].covers_from_ts
    }

    fn keys(&self) -> BTreeSet<&str> {
        self.events.iter().map(|e| e.event_key.as_str()).collect()
    }
}

fn collect_with(host: &FakeHost, mut req: Request, between: impl Fn(usize)) -> All {
    let mut all = All {
        pages: vec![],
        events: vec![],
    };
    for n in 0..5000 {
        let mut page = collect(host, &req);
        let size = serde_json::to_string(&page).unwrap().len();
        let max = if req.max_bytes == 0 {
            400_000
        } else {
            req.max_bytes.max(16_384)
        };
        assert!(size <= max as usize, "a page of {size} bytes");
        assert_eq!(page.done, page.next_cursor.is_empty());
        assert!(
            page.done || page.next_cursor != req.cursor,
            "no progress on page {n}"
        );
        assert!(page.next_cursor.len() < 1500);
        all.events.append(&mut page.events);
        req.cursor.clone_from(&page.next_cursor);
        let done = page.done;
        all.pages.push(page);
        if done {
            return all;
        }
        between(n);
    }
    panic!("did not finish");
}

fn collect_all(host: &FakeHost, req: Request) -> All {
    collect_with(host, req, |_| {})
}

fn record(sample: Sample) -> Vec<u8> {
    encode(LAYOUTS[0], &sample)
}

/// n failed logins, one per second, the last one at end.
fn failures(n: i64, end: i64) -> Vec<u8> {
    (0..n)
        .flat_map(|i| {
            record(Sample {
                kind: 6,
                secs: end - n + 1 + i,
                usec: i,
                ..LOGIN
            })
        })
        .collect()
}

fn gz(data: &[u8]) -> Vec<u8> {
    let mut w = flate2::write::GzEncoder::new(Vec::new(), flate2::Compression::fast());
    w.write_all(data).unwrap();
    w.finish().unwrap()
}

#[test]
fn an_empty_host_says_what_is_missing() {
    let all = collect_all(
        &FakeHost::new(),
        Request {
            now: NOW,
            ..Default::default()
        },
    );
    assert!(all.events.is_empty());
    for (path, reason) in [
        ("/run/utmp", "no such file"),
        ("/usr/bin/journalctl", "no journalctl"),
        ("/var/log/auth.log", "no such file"),
        ("/var/log/secure", "no such file"),
        ("/var/log/wtmp", "musl"),
        ("/var/log/btmp", "musl"),
        ("/var/lib/wtmpdb/wtmp.db", "not supported"),
    ] {
        let (available, got) = all.status(path);
        assert!(!available && got.contains(reason), "{path}: {got}");
    }
    assert!(all.errors().is_empty(), "{:?}", all.errors());
}

#[test]
fn wtmp_btmp_and_utmp() {
    let wtmp = [
        record(Sample {
            kind: 2,
            user: "reboot",
            line: "~",
            host: "6.8.0",
            secs: NOW - 300,
            ..LOGIN
        }),
        record(Sample {
            kind: 6,
            user: "LOGIN",
            line: "tty1",
            secs: NOW - 299,
            ..LOGIN
        }),
        record(Sample {
            secs: NOW - 200,
            ..LOGIN
        }),
        record(Sample {
            kind: 8,
            user: "",
            host: "",
            secs: NOW - 100,
            ..LOGIN
        }),
        record(Sample {
            kind: 77,
            secs: NOW - 100,
            ..LOGIN
        }),
        b"half a record".to_vec(),
    ];
    // Logged in long before the default start: still in utmp.
    let old = record(Sample {
        secs: NOW - 90 * DAY,
        ..LOGIN
    });
    let host = FakeHost::new()
        .file("/run/utmp", NOW, &old)
        .file("/var/log/wtmp", NOW, &wtmp.concat())
        .file(
            "/var/log/btmp",
            NOW,
            &record(Sample {
                kind: 6,
                user: "h4x\n\u{1b}[31m",
                secs: NOW,
                ..LOGIN
            }),
        );
    let all = collect_all(&host, request(&["utmp", "wtmp", "btmp"]));
    let kinds: Vec<_> = all.events.iter().map(|e| (e.source, e.kind)).collect();
    assert_eq!(
        kinds,
        [
            ("utmp", Kind::SessionActive),
            ("wtmp", Kind::Logout),
            ("wtmp", Kind::Login),
            ("wtmp", Kind::Boot),
            ("btmp", Kind::LoginFailed),
        ]
    );
    assert_eq!(all.events[2].user_known, Some(true));
    assert_eq!(all.events[4].user, "h4x\u{fffd}\u{fffd}[31m");
    assert_eq!(all.events[4].user_known, Some(false));
    let errors = all.errors();
    assert_eq!(
        errors,
        [
            "/var/log/wtmp: 1 incomplete record at the end, skipped",
            "/var/log/wtmp: 1 records are not valid, skipped",
        ]
    );
    assert!(all.pages[0].truncated);
}

/// A btmp of any size costs what the time asked for needs.
#[test]
fn a_huge_btmp_is_read_from_the_end() {
    let host = FakeHost::new().file("/var/log/btmp", NOW, &failures(200_000, NOW));
    let all = collect_all(&host, since(request(&["btmp"]), "btmp", NOW - 99));
    assert_eq!(all.events.len(), 100);
    assert!(
        host.bytes_read.get() < 1 << 20,
        "{} bytes read",
        host.bytes_read.get()
    );
    // One page is bounded too when everything is asked for.
    host.bytes_read.set(0);
    let page = collect(&host, &request(&["btmp"]));
    assert_eq!((page.events.len(), page.done), (1000, false));
    assert!(host.bytes_read.get() < 1 << 20);
    assert_eq!(page.events[0].ts_us / 1_000_000, NOW);
}

#[test]
fn one_old_record_does_not_end_the_file() {
    let clock = |secs| record(Sample { secs, ..LOGIN });
    // A boot with the clock at 1970, as on a Raspberry Pi.
    let wtmp = [clock(NOW - 50), clock(12), clock(NOW - 10)].concat();
    let host = FakeHost::new().file("/var/log/wtmp", NOW, &wtmp);
    assert_eq!(collect_all(&host, request(&["wtmp"])).events.len(), 2);
}

#[test]
fn rotated_files_newest_first() {
    let host = FakeHost::new()
        .file("/var/log/btmp", NOW, &failures(5, NOW))
        .file("/var/log/btmp.1", NOW - 100, &failures(5, NOW - 100))
        .file(
            "/var/log/btmp.2.gz",
            NOW - 200,
            &gz(&failures(3000, NOW - 200)),
        )
        .file("/var/log/btmp.3.xz", NOW - 4000, b"xz")
        .file(
            "/var/log/btmp.4.gz",
            NOW - 40 * DAY,
            b"too old to be opened",
        )
        .file(
            "/var/log/btmp-20260101.gz",
            NOW - 5000,
            &gz(&failures(5, NOW - 5000)),
        );
    let all = collect_all(&host, request(&["btmp"]));
    assert_eq!(all.events.len(), 3015);
    assert!(all.events.is_sorted_by_key(|e| -e.ts_us));
    assert_eq!(
        all.errors(),
        ["/var/log/btmp.3.xz: this compression is not supported, not read"]
    );
    // Complete down to the file that cannot be read.
    assert_eq!(all.covers("/var/log/btmp"), Some(NOW - 200 - 2999));
    let (available, reason) = all.status("/var/log/btmp");
    assert!(available && reason.contains("not everything older could be read"));
}

#[test]
fn a_rotation_between_pages_loses_nothing() {
    let old = failures(500, NOW - 5000);
    let current = failures(2500, NOW);
    let host = || {
        FakeHost::new().file("/var/log/btmp", NOW, &current).file(
            "/var/log/btmp.1",
            NOW - 5000,
            &old,
        )
    };
    let req = || Request {
        max_items: 700,
        ..request(&["btmp"])
    };
    let h = host();
    let want = collect_all(&h, req());
    assert_eq!(want.keys().len(), 3000);

    // Renamed: found again, nothing twice.
    let h = host();
    let all = collect_with(&h, req(), |n| {
        if n == 1 {
            h.rename("/var/log/btmp.1", "/var/log/btmp.2");
            h.rename("/var/log/btmp", "/var/log/btmp.1");
            h.put("/var/log/btmp", NOW, &failures(1, NOW + 5));
        }
    });
    assert_eq!((all.events.len(), all.keys()), (3000, want.keys()));
    assert!(all.errors().is_empty());

    // Compressed meanwhile: the content is the same.
    let h = host();
    let all = collect_with(&h, req(), |n| {
        if n == 1 {
            h.rename("/var/log/btmp", "/var/log/btmp.9");
            h.files.borrow_mut().remove("/var/log/btmp.9");
            h.rename("/var/log/btmp.1", "/var/log/btmp.2");
            h.put("/var/log/btmp.1.gz", NOW, &gz(&current));
        }
    });
    assert_eq!((all.events.len(), all.keys()), (3000, want.keys()));

    // Emptied and written again: started over, the same keys.
    let h = host();
    let all = collect_with(&h, req(), |n| {
        if n == 1 {
            h.put("/var/log/btmp", NOW, &failures(3, NOW + 5));
        }
    });
    assert_eq!(
        all.errors(),
        ["/var/log/btmp: changed while it was read, started again"]
    );
    assert!(all.events.len() < 3000 && all.keys().len() == 1400 + 3 + 500);

    // One that changes on every page ends.
    let h = host();
    let all = collect_with(&h, req(), |n| {
        h.put(
            "/var/log/btmp",
            NOW,
            &failures(2000 + n as i64, NOW + 2 * n as i64),
        )
    });
    assert!(
        all.errors().iter().any(|e| e.contains("kept changing")),
        "{:?}",
        all.errors()
    );
}

#[test]
fn keys_survive_rotation_and_repeated_records() {
    // The same record three times in one second.
    let same = record(Sample {
        secs: NOW - 5,
        ..LOGIN
    });
    let data = [failures(3000, NOW - 10), same.repeat(3), failures(2, NOW)].concat();
    let host = FakeHost::new().file("/var/log/btmp", NOW, &data);
    let first = collect_all(
        &host,
        Request {
            max_items: 70,
            ..request(&["btmp"])
        },
    );
    assert_eq!((first.events.len(), first.keys().len()), (3005, 3005));
    let host = FakeHost::new().file("/var/log/btmp-20260103.gz", NOW, &gz(&data));
    let second = collect_all(&host, request(&["btmp"]));
    assert_eq!(first.keys(), second.keys());
    let (available, reason) = second.status("/var/log/btmp");
    assert!(available && reason.starts_with("only rotated files were read"));
}

#[test]
fn unreadable_and_damaged_files() {
    let mut cut = gz(&failures(2000, NOW - 100));
    cut.truncate(cut.len() / 2);
    let host = FakeHost::new()
        .error("/var/log/btmp", HostError::PermissionDenied)
        .file("/var/log/btmp.1.gz", NOW, &cut)
        .file(
            "/var/log/btmp.2",
            NOW,
            &b"this is not a btmp file\n".repeat(100),
        )
        .error("/var/log/btmp.3", HostError::OutOfScope);
    let all = collect_all(&host, request(&["btmp"]));
    assert!(!all.events.is_empty());
    let (available, reason) = all.status("/var/log/btmp");
    assert!(
        available && reason.contains("permission denied; not everything could be read"),
        "{reason}"
    );
    assert_eq!(all.covers("/var/log/btmp"), None);
    let errors = all.errors();
    for want in [
        "/var/log/btmp.1.gz: cannot be unpacked in full",
        "/var/log/btmp.2: not in a known utmp format, not read",
        "/var/log/btmp.3: outside the plugin's scope",
    ] {
        assert!(
            errors.iter().any(|e| e.starts_with(want)),
            "{want}: {errors:?}"
        );
    }
}

#[test]
fn text_logs_infer_year_and_zone() {
    let log = "\
Dec 31 23:59:58 web sshd[7]: Accepted password for alice from 192.0.2.1 port 4 ssh2
Jan  1 00:00:01 web CRON[8]: pam_unix(cron:session): session opened for user root by (uid=0)
not a log line
Jan  1 00:00:02 web sudo:    alice : TTY=pts/0 ; PWD=/ ; USER=root ; COMMAND=/bin/ls
2026-01-02T08:00:00.5-05:00 web sshd-session[9]: Invalid user x from 192.0.2.9 port 5
Jan  3 06:00:00 web sshd[9]: half a li";
    let host = FakeHost::new()
        .file("/etc/localtime", 0, &tzif(NEW_YORK, -18_000))
        .file("/var/log/auth.log", NOW, log.as_bytes());
    let all = collect_all(&host, request(&["auth_log"]));
    let got: Vec<_> = all
        .events
        .iter()
        .map(|e| (e.kind, e.ts_us, e.ts_inferred))
        .collect();
    // 2026-01-01T05:00:00Z is midnight in New York.
    let midnight = 1_767_243_600_000_000;
    assert_eq!(
        got,
        [
            (Kind::InvalidUser, 1_767_358_800_500_000, false),
            (Kind::Sudo, midnight + 2_000_000, true),
            (Kind::Login, midnight - 2_000_000, true),
        ]
    );
    assert_eq!(
        (all.events[0].log_host.as_str(), all.events[0].pid),
        ("web", 9)
    );
    assert_eq!(all.errors(), [
        "/var/log/auth.log: 1 lines have no readable time, skipped",
        "/var/log/auth.log: the last line was still being written, left for the next collection",
    ]);
}

#[test]
fn identical_text_lines_have_their_own_keys() {
    let line =
        "Jan  3 11:00:00 web sudo:    alice : TTY=pts/0 ; PWD=/ ; USER=root ; COMMAND=/bin/ls\n";
    let host = FakeHost::new().file("/var/log/auth.log", NOW, line.repeat(5000).as_bytes());
    let one = collect_all(
        &host,
        Request {
            max_items: 1000,
            ..request(&["auth_log"])
        },
    );
    assert_eq!(one.events.len(), 5000);
    // More text follows, so chunks start elsewhere.
    let more = format!(
        "{}{}",
        line.repeat(20),
        "Jan  3 11:00:01 web cron[1]: x\n".repeat(20_000)
    );
    let host = FakeHost::new().file("/var/log/auth.log", NOW, more.as_bytes());
    let two = collect_all(&host, request(&["auth_log"]));
    assert_eq!((two.events.len(), two.keys().len()), (20, 20));
    assert!(two.keys().is_subset(&one.keys()));
}

#[test]
fn a_long_text_log_is_read_in_steps() {
    let lines: String = (0..20_000)
        .map(|i| {
            let (h, m, s) = (i / 3600, i / 60 % 60, i % 60);
            format!("2026-01-03T{h:02}:{m:02}:{s:02}Z web sshd[{i}]: Failed password for root from 192.0.2.1 port 4 ssh2\n")
        })
        .collect();
    let mut data = lines.into_bytes();
    // A line longer than a step.
    data.extend(vec![b'x'; 700_000]);
    data.extend(b"\n2026-01-03T09:00:00Z web sshd[1]: Failed password for root from 192.0.2.1 port 4 ssh2\n");
    for host in [
        FakeHost::new().file("/var/log/secure", NOW, &data),
        FakeHost::new().file("/var/log/secure.1.gz", NOW, &gz(&data)),
    ] {
        let all = collect_all(
            &host,
            Request {
                max_items: 5000,
                ..request(&["auth_log"])
            },
        );
        assert_eq!((all.events.len(), all.keys().len()), (20_001, 20_001));
        assert!(!all.errors().is_empty());
    }
}

fn failed(i: i64) -> String {
    format!(
        "Failed password for root from 192.0.2.1 port {} ssh2",
        1 + i
    )
}

#[test]
fn the_journal_is_paged_without_loss() {
    let us = (NOW - 5000) * 1_000_000;
    // Many entries with one time, more than a listing, and a clock that
    // is set back.
    let time = |i: i64| match i {
        500..2600 => us + 500,
        3000..3010 => us + 900_000_000,
        i => us + i,
    };
    let entries = (0..4000)
        .map(|i| entry(time(i), "sshd", &failed(i)))
        .collect();
    let mut host = FakeHost::new().journal(entries);
    for (max_items, old_systemd) in [(1000, false), (333, false), (1000, true)] {
        host.old_systemd = old_systemd;
        let all = collect_all(
            &host,
            Request {
                max_items,
                ..request(&["journal"])
            },
        );
        assert_eq!((all.events.len(), all.keys().len()), (4000, 4000));
        assert_eq!(
            all.status("/usr/bin/journalctl"),
            (true, "records start at 2026-01-03T10:36:40Z")
        );
        assert_eq!(all.covers("/usr/bin/journalctl"), Some(NOW - 5000));
        assert!(all.errors().is_empty());
        assert_eq!(all.events[0].remote_port, 4000);
    }
    // Output over the agent's limit loses its start: asked for less.
    host.max_output = 20_000;
    let all = collect_all(
        &host,
        since(request(&["journal"]), "journal", us / 1_000_000 + 800),
    );
    assert!(all.events.is_empty() || all.keys().len() >= 10);
}

#[test]
fn a_listing_cut_by_the_agent_is_asked_for_again() {
    let us = (NOW - 5000) * 1_000_000;
    let entries = (0..3000)
        .map(|i| entry(us + i, "sshd", &failed(i)))
        .collect();
    let mut host = FakeHost::new().journal(entries);
    host.max_output = 60_000;
    let all = collect_all(&host, request(&["journal"]));
    assert_eq!(all.keys().len(), 3000);
}

#[test]
fn journal_senders_are_checked() {
    let us = NOW * 1_000_000;
    let mut e: Vec<_> = (0..4).map(|i| entry(us + i, "sshd", &failed(i))).collect();
    e[0].extra = r#","_UID":"0","_EXE":"/usr/lib/openssh/sshd-session""#;
    e[1].extra = r#","_UID":"1000","_EXE":"/usr/bin/logger""#;
    e[2].extra = r#","_UID":"1000""#;
    e[3].extra = r#","_UID":"0""#;
    let all = collect_all(&FakeHost::new().journal(e), request(&["journal"]));
    let flags: Vec<_> = all.events.iter().rev().map(|e| e.flags.len()).collect();
    assert_eq!(flags, [0, 1, 1, 0]);
}

/// The text log is read for what the journal does not have, and only for
/// that.
#[test]
fn text_fills_in_for_the_journal() {
    let at = |s: i64| s * 1_000_000;
    let line = |hour: i64| {
        format!(
            "2026-01-03T{hour:02}:00:00Z web sshd[7]: {}\n",
            failed(hour)
        )
    };
    let text: String = (1..11).map(line).collect();
    let host = |journal| {
        FakeHost::new()
            .file("/var/log/auth.log", NOW, text.as_bytes())
            .journal(journal)
    };
    let req = || {
        let req = since(request(&["journal", "auth_log"]), "journal", NOW - DAY);
        since(req, "auth_log", NOW - DAY)
    };
    let count = |h: &FakeHost| {
        let all = collect_all(h, req());
        let journal = all.events.iter().filter(|e| e.source == "journal").count();
        (
            journal,
            all.events.len() - journal,
            all.status("/var/log/auth.log").1.contains("not read"),
        )
    };
    let hour = |h: i64| NOW - 12 * 3600 + h * 3600;
    let auth = |h: i64| entry(at(hour(h)), "sshd", &failed(h));

    // No journal, an empty one, and one without these programs.
    let mut none = host(vec![]);
    none.journal = None;
    assert_eq!(count(&none), (0, 10, false));
    assert_eq!(count(&host(vec![])), (0, 10, false));
    assert_eq!(
        count(&host(vec![entry(at(NOW - 2 * DAY), "cron", "x")])),
        (0, 10, false)
    );

    // Starts at 6: the text log has the hours before, and that one.
    assert_eq!(count(&host((6..11).map(auth).collect())), (5, 6, false));

    // Goes back to the start.
    let mut whole = vec![entry(at(NOW - DAY - 60), "cron", "x")];
    whole.extend((1..11).map(auth));
    let (journal, from_text, why) = count(&host(whole.clone()));
    assert_eq!((journal, from_text), (10, 0));
    assert!(why);

    // The agent does not see all of it.
    let mut limited = host(whole);
    limited.journal_stderr =
        "Hint: You are currently not seeing messages from other users and the system.\n".into();
    assert_eq!(count(&limited), (10, 10, false));
}

#[test]
fn journal_notes_are_reported() {
    let mut host = FakeHost::new().journal(vec![entry(NOW * 1_000_000, "sshd", "Accepted x")]);
    host.journal_stderr =
        "Journal file /var/log/journal/x/system@1.journal is truncated, ignoring file.\n".into();
    let all = collect_all(&host, request(&["journal"]));
    let errors = all.errors();
    assert!(
        errors.iter().any(|e| e.contains("ignoring file")),
        "{errors:?}"
    );
    assert!(errors.contains(&"journal: 1 messages could not be parsed, skipped"));
}

#[test]
fn sudo_commands_split_at_the_page_edge() {
    let us = NOW * 1_000_000;
    let mut entries = vec![];
    for i in 0..700 {
        entries.push(entry(
            us + 3 * i,
            "sudo",
            &format!("alice : TTY=pts/0 ; PWD=/ ; USER=root ; COMMAND=/bin/echo {i}"),
        ));
        entries.push(entry(
            us + 3 * i + 1,
            "sudo",
            "alice : (command continued) b",
        ));
        entries.push(entry(
            us + 3 * i + 2,
            "sudo",
            "alice : (command continued) c",
        ));
    }
    let host = FakeHost::new().journal(entries);
    for max_items in [37, 1000] {
        let all = collect_all(
            &host,
            Request {
                max_items,
                ..request(&["journal"])
            },
        );
        assert_eq!(all.keys().len(), 700);
        assert!(all.events.iter().all(|e| e.command.ends_with(" b c")));
        assert!(all.errors().is_empty());
    }
}

/// The largest event fits the smallest page.
#[test]
fn large_events_fit() {
    let quote = "\"".repeat(9000);
    let msg =
        format!("{quote} : {quote} ; TTY={quote} ; PWD={quote} ; USER={quote} ; COMMAND={quote}");
    let us = NOW * 1_000_000;
    let host = FakeHost::new().journal(vec![
        entry(us, "sudo", &msg[..15_000]),
        entry(
            us + 1,
            "sudo",
            &format!(
                "a : TTY=x ; PWD={} ; USER=b ; COMMAND={}",
                "\"".repeat(2000),
                "\"".repeat(9000)
            ),
        ),
    ]);
    let all = collect_all(
        &host,
        Request {
            max_bytes: 1,
            ..request(&["journal"])
        },
    );
    assert_eq!(all.events.len(), 1);
    assert!(all.events[0].flags.contains(&"command_truncated"));
    assert!(all.events[0].command.len() >= 1024);
    assert!(all.pages.iter().any(|p| p.truncated));
}

#[test]
fn start_times() {
    let wtmp = |days: i64| {
        record(Sample {
            secs: NOW - days * DAY,
            ..LOGIN
        })
    };
    let host = FakeHost::new().file(
        "/var/log/wtmp",
        NOW,
        &[wtmp(500), wtmp(31), wtmp(29), wtmp(0)].concat(),
    );
    assert_eq!(collect_all(&host, request(&["wtmp"])).events.len(), 2);
    // Without the time, that of the newest file.
    let req = Request {
        now: 0,
        ..request(&["wtmp"])
    };
    assert_eq!(collect_all(&host, req).events.len(), 2);
    let all = collect_all(&host, since(request(&["wtmp"]), "wtmp", 0));
    assert_eq!(all.events.len(), 4);
    assert!(all.errors()[0].contains("400 days"));
    let all = collect_all(
        &FakeHost::new(),
        Request {
            now: 0,
            ..request(&["wtmp"])
        },
    );
    assert!(all.errors().iter().any(|e| e.contains("time is not known")));
}

#[test]
fn odd_requests() {
    let host = FakeHost::new().file("/var/log/wtmp", NOW, &record(Sample { secs: NOW, ..LOGIN }));
    let page = collect(
        &host,
        &Request {
            cursor: "garbage".into(),
            ..Default::default()
        },
    );
    assert!(page.done && page.truncated && page.errors[0].starts_with("cursor"));
    let all = collect_all(&host, since(request(&["wtmp", "nope"]), "x", 1));
    assert_eq!(
        all.errors(),
        ["nope: not a source, ignored", "x: not a source, ignored"]
    );
    assert_eq!(all.events.len(), 1);
    let req: Request = serde_json::from_str("{}").unwrap();
    assert!(!collect_all(&host, req).events.is_empty());
}

/// How far back a log goes is said in its status, and why when that is
/// not to since.
#[test]
fn a_log_says_how_far_back_it_goes() {
    const LOG: &str = "/var/log/btmp";
    let day = |d: i64| failures(1, NOW - d * DAY);
    let current = [day(5), day(0)].concat();
    let host = || FakeHost::new().file(LOG, NOW, &current);
    let check = |name: &str, host: &FakeHost, covers: Option<i64>, reason: &str| {
        for max_items in [1, 1000] {
            let req = Request {
                max_items,
                ..request(&["btmp"])
            };
            let all = collect_all(host, req);
            assert_eq!(all.covers(LOG).map(|t| (NOW - t) / DAY), covers, "{name}");
            assert_eq!(all.status(LOG), (true, reason), "{name}");
        }
    };
    let start = "records start at 2025-12-29T12:00:00Z; older rotated files were not found";

    // Records from before the time asked for, 30 days ago.
    let full = host().file(
        "/var/log/btmp.1",
        NOW - 6 * DAY,
        &[day(31), day(6)].concat(),
    );
    check("full", &full, Some(31), "");
    // Nothing was written for a while before the rotation.
    let quiet = host().file("/var/log/btmp.1", NOW - 40 * DAY, &day(40));
    check("quiet", &quiet, Some(40), "");
    // The same with dates; monthly rotation, the date is before since.
    let dated = host().file("/var/log/btmp-20251201", NOW - 34 * DAY, &day(34));
    check("dated", &dated, Some(34), "");
    let empty = FakeHost::new()
        .file(LOG, NOW, b"")
        .file("/var/log/btmp.1", NOW - 40 * DAY, b"");
    check("empty after an old one", &empty, Some(40), "");

    check("young", &host(), Some(5), start);
    // A name that is not looked for: the same facts.
    let unknown = host().file("/var/log/btmp.old", NOW - 6 * DAY, &day(6));
    check("unknown name", &unknown, Some(5), start);
    // The clock at the first boot was not set.
    let clock = [failures(1, 12), current.clone()].concat();
    check(
        "clock",
        &FakeHost::new().file(LOG, NOW, &clock),
        Some(5),
        start,
    );

    check(
        "empty",
        &FakeHost::new().file(LOG, NOW, b""),
        None,
        "the log is empty",
    );
    let part = "records are complete from 2025-12-29T12:00:00Z; not everything older could be read";
    let mut unreadable = full;
    let denied = HostError::PermissionDenied;
    unreadable.errors.insert("/var/log/btmp.1".into(), denied);
    check("unreadable", &unreadable, Some(5), part);
    // One in the middle is missing.
    let missing = host().file("/var/log/btmp.2", NOW - 40 * DAY, &day(40));
    check("missing", &missing, Some(5), part);
    assert_eq!(
        collect_all(&missing, request(&["btmp"])).errors(),
        ["/var/log/btmp.1: not found, though there is an older one"]
    );

    let mut current = host();
    let denied = HostError::PermissionDenied;
    current.errors.insert(LOG.into(), denied);
    let all = collect_all(&current, request(&["btmp"]));
    assert_eq!(all.status(LOG), (false, "permission denied"));
    assert_eq!(all.covers(LOG), None);
    // utmp is not a history.
    let utmp = FakeHost::new().file("/run/utmp", NOW, &day(5));
    let all = collect_all(&utmp, request(&["utmp"]));
    assert_eq!(
        (all.status("/run/utmp"), all.covers("/run/utmp")),
        ((true, ""), None)
    );
}

/// The end of a gzip file over the limit is lost: it does not count as
/// read, though older records of it are.
#[test]
fn a_huge_gzip_file_is_not_covered() {
    let lines = |hour: i64, n: usize| {
        format!(
            "2026-01-02T{hour:02}:00:00Z web cron[1]: {}\n",
            "x".repeat(1000)
        )
        .repeat(n)
    };
    let mut w = flate2::write::GzEncoder::new(Vec::new(), flate2::Compression::fast());
    let part = lines(1, 4096);
    for _ in 0..40 {
        w.write_all(part.as_bytes()).unwrap();
    }
    let host = FakeHost::new()
        .file("/var/log/auth.log", NOW, lines(20, 1).as_bytes())
        .file(
            "/var/log/auth.log.1.gz",
            NOW - DAY / 2,
            &w.finish().unwrap(),
        );
    let req = Request {
        max_bytes: 700_000,
        ..request(&["auth_log"])
    };
    // Only to the start of the damaged file, not to all its lines.
    let all = collect_all(&host, since(req, "auth_log", NOW - 2 * DAY));
    let hours = |h: i64| NOW - DAY - 12 * 3600 + h * 3600;
    assert_eq!(all.covers("/var/log/auth.log"), Some(hours(20)));
    assert!(all.errors()[0].contains("only the first 128 MiB"));
    let (available, reason) = all.status("/var/log/auth.log");
    assert!(available && reason.contains("not everything older could be read"));
}

#[test]
fn the_journal_says_how_far_back_it_goes() {
    const LOG: &str = "/usr/bin/journalctl";
    let at = |days: i64, tag| entry((NOW - days * DAY) * 1_000_000, tag, &failed(1));
    let check = |journal: Vec<_>, covers: Option<i64>, reason: &str| {
        for old_systemd in [false, true] {
            let mut host = FakeHost::new().journal(journal.clone());
            host.old_systemd = old_systemd;
            let all = collect_all(&host, request(&["journal"]));
            assert_eq!(all.covers(LOG).map(|t| (NOW - t) / DAY), covers);
            assert_eq!(all.status(LOG), (true, reason));
        }
    };
    check(vec![at(32, "cron"), at(1, "sshd")], Some(32), "");
    // Its first entry is not one of the collected ones.
    let start = "records start at 2025-12-24T12:00:00Z";
    check(vec![at(10, "cron"), at(1, "sshd")], Some(10), start);
    let none = format!("no sshd, sudo or su entries; {start}");
    check(vec![at(10, "cron")], Some(10), &none);
    // A user's own file goes back further than the system's.
    let mut user = at(31, "app");
    user.extra = r#","_UID":"1000""#;
    check(vec![user, at(10, "cron"), at(1, "sshd")], Some(10), start);
    let gap = "nothing in the week before the time asked for, an older entry is from 2025-09-25T12:00:00Z";
    check(vec![at(100, "cron"), at(1, "sshd")], Some(1), gap);

    let mut host = FakeHost::new().journal(vec![at(1, "sshd")]);
    host.journal_stderr = "Hint: You are currently not seeing messages from other users.".into();
    let all = collect_all(&host, request(&["journal"]));
    assert_eq!(all.covers(LOG), None);
    let all = collect_all(&FakeHost::new().journal(vec![]), request(&["journal"]));
    assert_eq!((all.status(LOG).0, all.covers(LOG)), (false, None));
}

/// Without failed attempts everything else comes, with the same keys, and
/// it can be asked for from the middle.
#[test]
fn failed_attempts_can_be_left_out() {
    let others = [
        "Accepted publickey for alice from 203.0.113.7 port 50022 ssh2: ED25519 SHA256:x",
        "Disconnected from user alice 203.0.113.7 port 50022",
        "pam_unix(sshd:session): session opened for user alice(uid=1000) by (uid=0)",
    ];
    let failed = [
        "Failed password for root from 198.51.100.9 port 4 ssh2",
        "Invalid user oracle from 198.51.100.9 port 4",
        "User eve from 198.51.100.9 not allowed because not listed in AllowUsers",
        "Connection closed by authenticating user root 198.51.100.9 port 4 [preauth]",
        "Disconnected from invalid user oracle 198.51.100.9 port 4 [preauth]",
        "pam_unix(sshd:auth): authentication failure; logname= uid=0 euid=0 tty=ssh ruser= rhost=198.51.100.9  user=root",
    ];
    let line = |i: i64| match i % 500 {
        n @ 0..=2 => others[n as usize],
        _ => failed[(i % 6) as usize],
    };
    let entries = (0..6000)
        .map(|i| entry((NOW - 6000 + i) * 1_000_000, "sshd", line(i)))
        .collect();
    let text: String = (0..60_000)
        .map(|i| {
            let at = crate::time::rfc3339(NOW - 60_000 + i);
            format!("{at} web sshd[7]: {}\n", line(i))
        })
        .collect();
    let cases = [
        ("journal", FakeHost::new().journal(entries), 36),
        (
            "auth_log",
            FakeHost::new().file("/var/log/auth.log", NOW, text.as_bytes()),
            360,
        ),
    ];
    for (source, host, want) in cases {
        let all = collect_all(&host, request(&[source]));
        let mut req = request(&[source]);
        req.without_failed = true;
        let kept = collect_all(&host, req.clone());
        assert_eq!(kept.events.len(), want, "{source}");
        assert!(kept.events.iter().all(|e| !e.is_failed_attempt()));
        assert!(kept.keys().is_subset(&all.keys()));
        assert_eq!(kept.errors(), all.errors());

        let first = collect(&host, &request(&[source]));
        let mut seen = first
            .events
            .iter()
            .filter(|e| !e.is_failed_attempt())
            .count();
        req.cursor = first.next_cursor;
        seen += collect_all(&host, req).events.len();
        assert_eq!(seen, want, "{source}, from the second page");
    }
}

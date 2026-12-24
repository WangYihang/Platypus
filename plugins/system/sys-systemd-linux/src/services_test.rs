use super::*;
use collector::fake::FakeHost;

const SHOWN: &str = include_str!("../testdata/systemctl_show.txt");
const RC: &str = include_str!("../testdata/rc_status.txt");
/// Of systemctl 255 in a container.
const NOT_BOOTED: &str = "System has not been booted with systemd as init system (PID 1). Can't operate.\nFailed to connect to bus: Host is down\n";

type Answer = Result<ExecOutput, HostError>;

fn exits(exit_code: i32, stdout: &str, stderr: &str) -> Answer {
    Ok(ExecOutput {
        exit_code,
        stdout: stdout.into(),
        stderr: stderr.into(),
        ..Default::default()
    })
}

/// A host with these answers, by the name of the command.
fn on(systemctl: Answer, rc_status: Answer, req: &Request) -> Result<Response, String> {
    let run = |command: &str, args: &[&str]| match command {
        "/bin/systemctl" => {
            assert_eq!(args, SHOW);
            systemctl.clone()
        }
        "/bin/rc-status" => {
            assert_eq!(args, ["-f", "ini"]);
            rc_status.clone()
        }
        _ => Err(HostError::NotFound),
    };
    collect(&FakeHost::new(|_| false), &run, req)
}

const NONE: Answer = Err(HostError::NotFound);

fn shown() -> Services {
    let got = on(exits(0, SHOWN, ""), NONE, &Request::default()).unwrap();
    assert_eq!(
        (got.manager, got.done, got.unavailable),
        ("systemd", true, "")
    );
    got.items.into_iter().map(|s| (s.name.clone(), s)).collect()
}

#[test]
fn how_services_failed() {
    let all = shown();
    for (name, result, exit_code, signal, restarts) in [
        ("backup-db", "exit-code", Some(1), None, 0),
        ("signal", "signal", None, Some(11), 0),
        ("timeout", "timeout", None, Some(15), 0),
        ("oom", "oom-kill", None, Some(9), 0),
        ("pre", "exit-code", None, None, 0),
        ("fast-loop", "exit-code", Some(3), None, 5),
    ] {
        let s = &all[&format!("{name}.service")];
        assert_eq!(
            (s.active.as_str(), s.result.as_str()),
            ("failed", result),
            "{name}"
        );
        assert_eq!((s.exit_code, s.signal), (exit_code, signal), "{name}");
        assert_eq!(s.restarts, Some(restarts), "{name}");
        assert!(s.changed_at_unix > 0, "{name}");
    }
}

#[test]
fn a_slow_loop_never_fails() {
    let s = &shown()["slow-loop.service"];
    assert_eq!(
        (s.active.as_str(), s.sub.as_str()),
        ("activating", "auto-restart")
    );
    assert_eq!((s.restarts, s.exit_code), (Some(6), Some(4)));
}

#[test]
fn a_timer_and_the_last_run_of_its_job() {
    let all = shown();
    let timer = &all["backup-ok.timer"];
    let want = Item {
        name: "backup-ok.timer".into(),
        load: "loaded".into(),
        active: "active".into(),
        sub: "elapsed".into(),
        result: "success".into(),
        changed_at_unix: 1798008617,
        triggers: "backup-ok.service".into(),
        triggered_at_unix: 1798008615,
        ..Default::default()
    };
    assert_eq!(*timer, want);
    let job = &all[&timer.triggers];
    assert_eq!(
        (job.active.as_str(), job.result.as_str()),
        ("inactive", "success")
    );
    assert_eq!((job.exit_code, job.exited_at_unix), (Some(0), 1798008617));
    assert_eq!(all["never.timer"].triggered_at_unix, 0);
    let busy = &all["busy.service"];
    assert_eq!((busy.exit_code, busy.exited_at_unix), (None, 0));
}

#[test]
fn units_that_do_not_exist_are_left_out() {
    assert!(SHOWN.contains("Id=nosuch.service"));
    assert!(!shown().contains_key("nosuch.service"));
    let removed = "Id=x.service\nLoadState=not-found\nActiveState=failed\n";
    assert!(systemd(removed).contains_key("x.service"));
}

#[test]
fn no_property_with_passwords_is_asked_for() {
    let args = SHOW.join(" ");
    assert!(!args.contains("ExecStart") && !args.contains("Environment"));
}

#[test]
fn openrc_where_systemd_does_not_run() {
    for systemctl in [NONE, exits(1, "", NOT_BOOTED)] {
        let got = on(systemctl, exits(0, RC, ""), &Request::default()).unwrap();
        assert_eq!((got.manager, got.done), ("openrc", true));
        let items = got.items.iter();
        let states: Vec<_> = items.map(|s| (&*s.name, &*s.active, s.restarts)).collect();
        let want = [
            ("crash", "crashed", None),
            ("gaveup", "stopped", None),
            ("good", "started", Some(0)),
            ("loop", "started", Some(5)),
            ("nostart", "stopped", None),
            ("recorder", "started", None),
        ];
        assert_eq!(states, want);
    }
}

#[test]
fn neither_is_not_available_and_a_failure_is_an_error() {
    // What rc-status of Alpine 3.22 says when OpenRC did not start the host.
    let idle = "[sysinit]\n[Dynamic hotplugged]\n[Dynamic needed/wanted]\n[Dynamic manual]\n";
    for (systemctl, rc) in [
        (NONE, NONE),
        (exits(1, "", NOT_BOOTED), NONE),
        (NONE, exits(0, idle, "")),
    ] {
        let got = on(systemctl, rc, &Request::default()).unwrap();
        assert_eq!(
            (got.manager, got.unavailable),
            ("", "neither systemd nor OpenRC")
        );
        assert!(got.done && got.items.is_empty());
    }
    let cut = ExecOutput {
        stdout_truncated: true,
        ..Default::default()
    };
    for (systemctl, want) in [
        (
            exits(1, "", "Failed to list units: x\n"),
            "exit code 1: Failed to list units",
        ),
        (exits(-1, "", ""), "no answer within"),
        (Ok(cut), "over 4 MiB"),
        (Err(HostError::OutOfScope), "outside"),
    ] {
        let err = on(systemctl, NONE, &Request::default()).unwrap_err();
        assert!(err.contains(want), "{err}");
    }
}

#[test]
fn pages_go_on_after_the_last_name() {
    let all: Vec<String> = shown().into_keys().collect();
    let mut req = Request {
        max_items: 4,
        ..Default::default()
    };
    let mut got = Vec::new();
    loop {
        let page = on(exits(0, SHOWN, ""), NONE, &req).unwrap();
        assert!(page.items.len() <= 4);
        got.extend(page.items.into_iter().map(|s| s.name));
        if page.done {
            assert_eq!(page.next_cursor, "");
            break;
        }
        req.cursor = page.next_cursor;
    }
    assert_eq!(got, all);
}

#[test]
fn times() {
    for (text, want) in [
        ("Thu 1970-01-01 00:00:01 UTC", 1),
        ("Thu 2024-02-29 23:59:59 UTC", 1_709_251_199),
        ("Wed 2026-12-23 06:36:16 UTC", 1_798_007_776),
        ("Wed 2026-12-23 06:36:16 CET", 0),
        ("n/a", 0),
        ("", 0),
    ] {
        assert_eq!(unix(text), want, "{text}");
    }
}

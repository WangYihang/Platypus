use super::*;
use collector::fake::{allowed, FakeHost};
use std::cell::RefCell;

const ABOUT: &str = "nginx version: nginx/1.22.1\nconfigure arguments: --prefix=/usr/share/nginx \
    --conf-path=/etc/nginx/nginx.conf --pid-path=/run/nginx.pid --http-log-path=/var/log/nginx/access.log \
    --http-client-body-temp-path=/var/lib/nginx/body\n";
const CONF: &str = r#"
error_log /var/log/nginx/error.log;
http {
  log_format short '$msec $status';
  access_log /var/log/nginx/access.log;
  server {
    listen 80; listen [::]:80;
    server_name shop.example www.shop.example;
    location / { proxy_pass http://admin:hunter2@10.0.0.9; proxy_set_header Authorization "Bearer hunter2"; }
  }
  server {
    listen 443 ssl; server_name shop.example; ssl_certificate ssl/shop.pem; ssl_certificate_key ssl/shop.key;
    access_log /var/log/nginx/shop.log short; location /x { access_log off; }
  }
}
stream { server { listen 5432; } }
"#;
const LISTEN: &str = "  0: 00000000:0050 00000000:0000 0A 0:0 0:0 0 0 0 1\n  1: 00000000:01BB 00000000:0000 0A 0:0 0:0 0 0 0 2\n  \
    2: 00000000:1538 00000000:0000 0A 0:0 0:0 0 0 0 3\n";

/// A program that keeps which commands were asked.
struct Program {
    test: ExecOutput,
    asked: RefCell<Vec<String>>,
}

impl Program {
    fn new(exit_code: i32, stderr: &str) -> Self {
        let test = ExecOutput {
            exit_code,
            stderr: stderr.into(),
            ..Default::default()
        };
        Program {
            test,
            asked: RefCell::default(),
        }
    }
}

impl FixedCommands for Program {
    fn command(&self, name: &str) -> Result<ExecOutput, HostError> {
        self.asked.borrow_mut().push(name.into());
        match name {
            "nginx-version" => Ok(ExecOutput {
                stderr: ABOUT.into(),
                ..Default::default()
            }),
            "nginx-test" => Ok(self.test.clone()),
            _ => Err(HostError::NotFound),
        }
    }
}

fn host() -> FakeHost {
    FakeHost::new(|p| allowed(include_str!("../plugin.yaml"), p))
        .file("/etc/nginx/nginx.conf", CONF)
        .file("/proc/1/comm", "init\n")
        .file("/proc/7/comm", "nginx\n")
        .file("/proc/net/tcp", &format!("header\n{LISTEN}"))
        .file("/run/nginx.pid", "7\n")
        .file("/var/lib/nginx/body/x", "")
        .file("/var/log/nginx/error.log", "")
        .file("/var/log/nginx/access.log", "")
        .file("/var/log/nginx/shop.log", "")
}

#[test]
fn finds_sites_certificates_and_logs() {
    let found = find(&host(), &Program::new(0, "")).unwrap();
    let sites: Vec<_> = found
        .sites
        .iter()
        .map(|s| (s.names.join(" "), s.addresses.join(" ")))
        .collect();
    let site = |n: &str, a: &str| (n.to_string(), a.to_string());
    assert_eq!(
        sites,
        [
            site("shop.example www.shop.example", "80 [::]:80"),
            site("shop.example", "443 (TLS)")
        ]
    );
    assert_eq!(
        found.certificates["/etc/nginx/ssl/shop.pem"],
        ["shop.example"]
    );
    let logs: Vec<_> = found
        .logs
        .iter()
        .map(|l| (l.path.as_str(), l.format.clone()))
        .collect();
    let short = Format::Nginx("$msec $status".into());
    assert_eq!(
        logs,
        [
            ("/var/log/nginx/access.log", Format::Nginx(COMBINED.into())),
            ("/var/log/nginx/shop.log", short)
        ]
    );
    let server = &found.server;
    assert_eq!(
        (server.configuration, server.version.as_str(), server.level),
        ("valid", "1.22.1", "ok")
    );
    assert!(found.notes.is_empty(), "{:?}", found.notes);
    assert!(!format!("{found:?}").contains("hunter2"));
}

#[test]
fn a_mistake_is_told_without_the_text_of_the_configuration() {
    let conf = "/etc/nginx/nginx.conf:9";
    for (said, problem, place) in [
        (
            r#"unknown directive "hunter2" in /etc/nginx/nginx.conf:9"#,
            "unknown directive …",
            conf,
        ),
        (
            r#"unknown directive "it's"hunter2" in /etc/nginx/nginx.conf:9"#,
            "unknown directive …",
            conf,
        ),
        (
            r#""listen in /hunter2" is duplicate in /etc/nginx/nginx.conf:9"#,
            "… is duplicate",
            conf,
        ),
        (
            "unknown directive \"hunter2\nhunter2\" in /etc/nginx/nginx.conf:9",
            "unknown directive …",
            "",
        ),
        (
            r#"cannot load "x in /hunter2": failed"#,
            "cannot load …: failed",
            "",
        ),
    ] {
        let said = format!(
            "nginx: [warn] x\n2026/12/23 17:40:36 [emerg] 1#1: {said}\nnginx: test failed\n"
        );
        let server = find(&host(), &Program::new(1, &said)).unwrap().server;
        assert_eq!(
            (server.configuration, server.level),
            ("invalid", "critical")
        );
        assert_eq!(
            (server.problem.as_str(), server.place.as_str()),
            (problem, place),
            "{said}"
        );
    }
}

/// What nginx 1.26 says to a user who is not root.
#[test]
fn what_the_agent_may_not_open_is_no_mistake() {
    let log = "nginx: [alert] could not open error log file: open() \"/var/log/nginx/error.log\" failed (13: Permission denied)\n";
    let pid = "2026/12/24 16:00:00 [emerg] 9#9: open() \"/run/nginx.pid\" failed (13: Permission denied)\n";
    let key = "2026/12/24 16:00:00 [emerg] 9#9: cannot load certificate key \"/etc/nginx/ssl/shop.key\": BIO_new_file() failed \
        (SSL: error:8000000D:system library::Permission denied:calling fopen(/etc/nginx/ssl/shop.key, r) error:10080002:BIO routines::system lib)\n";
    for said in [log.to_string() + pid, log.to_string() + key] {
        let found = find(&host(), &Program::new(1, &said)).unwrap();
        assert_eq!(
            (found.server.configuration, found.server.level),
            ("not_tested", "ok")
        );
        assert_eq!(found.notes, [note("nginx -t", "test_was_refused")]);
    }
    let mistake = "[emerg] 9#9: unknown directive \"Permission denied\" in /etc/nginx/nginx.conf:9";
    let server = find(&host(), &Program::new(1, &(log.to_string() + mistake)))
        .unwrap()
        .server;
    assert_eq!(
        (server.configuration, server.place.as_str()),
        ("invalid", "/etc/nginx/nginx.conf:9")
    );
}

/// The agent is root, and the test loads modules.
#[test]
fn does_not_test_what_others_than_root_may_change() {
    for (path, mode, uid) in [
        ("/etc/nginx/nginx.conf", 0o644, Some(33)),
        ("/etc/nginx/nginx.conf", 0o664, Some(0)),
        ("/etc/nginx", 0o777, Some(0)),
        ("/etc/nginx/nginx.conf", 0o644, None),
    ] {
        let host = host().stat_as(path, |s| (s.mode, s.uid) = (mode, uid));
        let program = Program::new(0, "");
        let found = find(&host, &program).unwrap();
        assert!(
            found.notes.contains(&note(path, "test_not_of_root")),
            "{:?}",
            found.notes
        );
        assert_eq!(*program.asked.borrow(), ["nginx-version"]);
    }
}

#[test]
fn does_not_run_a_test_that_would_change_something() {
    let without = |path: &str| {
        let mut host = host();
        host.files.remove(path);
        host
    };
    for (host, about, why) in [
        (
            without("/proc/7/comm"),
            "nginx -t",
            "test_needs_nginx_running",
        ),
        (
            without("/run/nginx.pid"),
            "/run/nginx.pid",
            "test_would_create",
        ),
        (
            without("/var/log/nginx/shop.log"),
            "/var/log/nginx/shop.log",
            "test_would_create",
        ),
        (
            without("/var/lib/nginx/body/x"),
            "/var/lib/nginx/body",
            "test_would_create",
        ),
        (without("/proc/net/tcp"), "port 80", "test_would_open"),
        (
            host().file("/etc/nginx/nginx.conf", "error_log /srv/e.log;"),
            "/srv/e.log",
            "test_may_create",
        ),
    ] {
        let program = Program::new(0, "");
        let found = find(&host, &program).unwrap();
        assert_eq!(found.server.configuration, "not_tested");
        assert!(
            found.notes.contains(&note(about, why)),
            "{why}: {:?}",
            found.notes
        );
        assert_eq!(*program.asked.borrow(), ["nginx-version"]);
    }
}

#[test]
fn reads_the_port_of_a_listen() {
    for (listen, want) in [
        ("8080", Some(8080)),
        ("[::1]:81", Some(81)),
        ("*:82", Some(82)),
        ("localhost", Some(80)),
        ("unix:/run/x", None),
    ] {
        assert_eq!(port(listen), want, "{listen}");
    }
}

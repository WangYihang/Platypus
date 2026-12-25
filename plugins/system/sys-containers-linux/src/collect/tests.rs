use super::*;
use collector::fake::FakeHost;
use collector::host::HostError;
use serde_json::json;
use std::cell::RefCell;

// Printed by docker 29.10, podman 4.9 and crictl 1.35 with containerd 2.4,
// for containers that have "hunter2" wherever a secret can be.
const DOCKER: &str = include_str!("../../testdata/docker_inspect.json");
const DOCKER_IMAGE: &str = include_str!("../../testdata/docker_image.json");
const PODMAN: &str = include_str!("../../testdata/podman_inspect.json");
const CRICTL: &str = include_str!("../../testdata/crictl_inspect.json");
const T1: &str = "bf6f34bdec2703646190970e0dd80ce99e5ba02c7464fecaccffc6e795339fa4";

type Answer = Result<ExecOutput, HostError>;

struct Fake<F: Fn(&str, &[String]) -> Answer> {
    answer: F,
    asked: RefCell<Vec<String>>,
}

impl<F: Fn(&str, &[String]) -> Answer> Commands for Fake<F> {
    fn exec(&self, command: &str, args: &[String]) -> Answer {
        self.asked
            .borrow_mut()
            .push(format!("{command} {}", args.join(" ")));
        (self.answer)(command, args)
    }
}

fn second(args: &[String]) -> &str {
    args.get(1).map_or("", String::as_str)
}

fn ok(stdout: &str) -> Answer {
    Ok(ExecOutput {
        stdout: stdout.into(),
        ..Default::default()
    })
}

fn fails(stderr: &str) -> Answer {
    Ok(ExecOutput {
        exit_code: 1,
        stderr: stderr.into(),
        ..Default::default()
    })
}

/// run walks the pages and returns all items, how many pages there were and
/// what was asked.
fn run(
    answer: impl Fn(&str, &[String]) -> Answer,
    max_items: usize,
) -> (Vec<Value>, usize, Vec<String>) {
    run_on(&docker_runs(), answer, max_items)
}

fn empty_host() -> FakeHost {
    FakeHost::new(|_| true)
}

fn docker_runs() -> FakeHost {
    empty_host()
        .file("/run/docker.pid", "7")
        .file("/proc/7/comm", "dockerd\n")
}

fn run_on(
    host: &FakeHost,
    answer: impl Fn(&str, &[String]) -> Answer,
    max_items: usize,
) -> (Vec<Value>, usize, Vec<String>) {
    let commands = Fake {
        answer,
        asked: RefCell::default(),
    };
    let mut req = Request {
        max_items,
        ..Default::default()
    };
    let (mut items, mut pages) = (Vec::new(), 0);
    loop {
        let page = collect(host, &commands, &req).unwrap();
        pages += 1;
        items.extend(page.items.iter().map(|i| serde_json::to_value(i).unwrap()));
        if page.done {
            return (items, pages, commands.asked.into_inner());
        }
        assert!(pages < 200, "it does not end: {}", page.next_cursor);
        req.cursor = page.next_cursor;
    }
}

fn of<'a>(items: &'a [Value], kind: &str) -> Vec<&'a Value> {
    items.iter().filter(|i| i["item"] == kind).collect()
}

fn ids_of(docs: &str) -> String {
    documents(docs)
        .iter()
        .map(|d| engine::str_at(d, "/Id").to_string() + "\n")
        .collect()
}

#[test]
fn docker() {
    let (items, _, asked) = run(
        |cmd, args| match (cmd, args[0].as_str(), second(args)) {
            ("/usr/bin/docker", "info", _) => ok(
                r#""29.10.1" ["[DEPRECATION NOTICE]: API is accessible on http://0.0.0.0:2375 without encryption.\n  Refer to","WARNING: http://user:hunter2@proxy"]"#,
            ),
            ("/usr/bin/docker", "ps", _) => ok(&ids_of(DOCKER)),
            ("/usr/bin/docker", "inspect", _) => ok(DOCKER),
            // The list repeats an image for each tag.
            ("/usr/bin/docker", "image", "ls") => {
                ok(&(ids_of(DOCKER_IMAGE) + &ids_of(DOCKER_IMAGE)))
            }
            ("/usr/bin/docker", "image", "inspect") => ok(DOCKER_IMAGE),
            _ => Err(HostError::NotFound),
        },
        0,
    );
    let runtimes = of(&items, "runtime");
    assert_eq!(
        runtimes[0],
        &json!({"item": "runtime", "runtime": "docker", "status": "ok", "version": "29.10.1", "open_api": ["http://0.0.0.0:2375"]})
    );
    assert_eq!(
        (&runtimes[1]["runtime"], &runtimes[1]["status"]),
        (&json!("podman"), &json!("missing"))
    );
    assert_eq!(
        runtimes[2]["message"],
        "no crictl command in /usr/bin/crictl or /usr/local/bin/crictl"
    );

    let all = of(&items, "container");
    let t1 = all.iter().find(|c| c["name"] == "t1").unwrap();
    assert_eq!(t1["privileged"], true);
    assert_eq!(t1["host_namespaces"], json!(["network", "pid"]));
    assert_eq!(t1["command"], "sleep 9999");
    assert_eq!(t1["state"], "running");
    assert_eq!(t1["finished"], "");
    assert_eq!(
        t1["mounts"][1],
        json!({"kind": "bind", "source": "/var/run/docker.sock", "destination": "/var/run/docker.sock", "writable": true})
    );
    let w1 = all.iter().find(|c| c["name"] == "w1").unwrap();
    assert_eq!(
        w1["ports"],
        json!([{"host_ip": "127.0.0.1", "host_port": 18080, "container_port": 80, "protocol": "tcp"}])
    );
    assert_eq!(w1["mounts"][0]["source"], "data443");
    assert_eq!(
        (&w1["restart"], &w1["user"], &w1["read_only_rootfs"]),
        (&json!("on-failure:3"), &json!("1000"), &json!(true))
    );
    assert_eq!(w1["cap_add"], json!(["NET_ADMIN"]));
    assert_eq!(w1["command"], "sh -c 'echo hi'");
    assert_eq!(
        w1["labels"],
        json!([{"name": "com.docker.compose.project", "value": "shop"}, {"name": "token"}])
    );

    let images = of(&items, "image");
    assert_eq!(images.len(), 1);
    assert_eq!(images[0]["id"], t1["image_id"]);
    assert_eq!(images[0]["size"], 12102484);
    let text = serde_json::to_string(&items).unwrap();
    assert!(
        !text.contains("hunter2") && !text.contains("SECRET"),
        "{text}"
    );
    assert!(asked.iter().all(|a| !a.contains("hunter2")));
}

#[test]
fn podman_and_its_docker_command() {
    let (items, _, _) = run(
        |cmd, args| match (cmd, args[0].as_str(), second(args)) {
            ("/usr/bin/docker", ..) => fails(
                "Emulate Docker CLI using podman. Create /etc/containers/nodocker to quiet msg.",
            ),
            ("/usr/bin/podman", "info", _) => ok("\"4.9.3\" true\n"),
            ("/usr/bin/podman", "ps", _) => ok(&ids_of(PODMAN)),
            ("/usr/bin/podman", "inspect", _) => ok(PODMAN),
            ("/usr/bin/podman", "image", "ls") => ok(""),
            _ => Err(HostError::NotFound),
        },
        0,
    );
    let runtimes = of(&items, "runtime");
    assert_eq!(
        (&runtimes[0]["status"], &runtimes[1]["version"]),
        (&json!("missing"), &json!("4.9.3"))
    );
    assert_eq!(
        runtimes[1]["message"],
        "the agent does not run as root, so only its own user's are listed"
    );
    let c = of(&items, "container")[0];
    assert_eq!(
        (&c["name"], &c["image"], &c["state"]),
        (
            &json!("p1"),
            &json!("docker.io/library/alpine:3.20"),
            &json!("created")
        )
    );
    assert_eq!(
        (&c["cap_add"], &c["cap_drop"]),
        (&json!(["SYS_ADMIN"]), &json!(["CHOWN"]))
    );
    assert_eq!(
        (&c["security"], &c["devices"]),
        (&json!(["seccomp=unconfined"]), &json!(["/dev/null"]))
    );
    assert_eq!(c["host_namespaces"], json!(["network", "pid"]));
    assert!(!serde_json::to_string(&items).unwrap().contains("hunter2"));
}

#[test]
fn crictl() {
    let id = documents(CRICTL)[0]["status"]["id"]
        .as_str()
        .unwrap()
        .to_string();
    let images = r#"{"images": [{"id": "sha256:b", "repoTags": ["<none>:<none>"], "size": "12"}, {"id": "sha256:a", "repoTags": ["x:1"], "size": "3641182"}]}"#;
    let (items, _, _) = run(
        |cmd, args| match (cmd, args[0].as_str()) {
            ("/usr/local/bin/crictl", "version") => {
                ok("Version:  0.1.0\nRuntimeName:  containerd\nRuntimeVersion:  v2.4.2\n")
            }
            ("/usr/local/bin/crictl", "ps") => ok(&id),
            ("/usr/local/bin/crictl", "inspect") => ok(CRICTL),
            ("/usr/local/bin/crictl", "images") => ok(images),
            _ => Err(HostError::NotFound),
        },
        0,
    );
    assert_eq!(of(&items, "runtime")[2]["version"], "containerd v2.4.2");
    let c = of(&items, "container")[0];
    assert_eq!(
        (&c["name"], &c["pod"], &c["state"]),
        (&json!("c1"), &json!("pod1"), &json!("running"))
    );
    assert_eq!(
        (&c["privileged"], &c["host_namespaces"]),
        (&json!(true), &json!(["network", "pid"]))
    );
    assert_eq!(
        c["mounts"],
        json!([{"kind": "bind", "source": "/etc", "destination": "/h", "writable": false}])
    );
    assert_eq!(
        (&c["command"], &c["security"]),
        (&json!("sleep 9999"), &json!(["seccomp=none"]))
    );
    let sizes: Vec<_> = of(&items, "image")
        .iter()
        .map(|i| (i["id"].clone(), i["size"].clone(), i["tags"].clone()))
        .collect();
    assert_eq!(
        sizes,
        [
            (json!("a"), json!(3641182), json!(["x:1"])),
            (json!("b"), json!(12), json!([]))
        ]
    );
    assert!(!serde_json::to_string(&items).unwrap().contains("hunter2"));
}

#[test]
fn cri_dockerd_is_not_listed_twice() {
    let (items, ..) = run(
        |cmd, _| match cmd {
            "/usr/bin/crictl" => ok("RuntimeName:  docker\nRuntimeVersion:  28.0.0\n"),
            _ => Err(HostError::NotFound),
        },
        0,
    );
    assert_eq!(
        items[2]["message"],
        "crictl lists the containers of Docker here"
    );
}

// By the documentation of CRI-O; there is none to try it on.
#[test]
fn cri_o() {
    let doc = json!({"status": {"id": "x"}, "info": {"privileged": false, "runtimeSpec": {
        "process": {"capabilities": {"bounding": ["CAP_CHOWN", "CAP_SYS_PTRACE"]}},
        "linux": {"namespaces": [{"type": "pid"}, {"type": "ipc"}, {"type": "mount"}], "seccomp": {}}}}});
    let c = cri::container(&doc);
    assert_eq!(c.host_namespaces, ["network"]);
    assert_eq!(c.cap_add, ["SYS_PTRACE"]);
    assert!(c.security.is_empty());
}

#[test]
fn every_reason_is_told() {
    let (items, ..) = run(
        |cmd, _| {
            match cmd {
            "/usr/bin/docker" => fails("permission denied while trying to connect to the docker API at unix:///var/run/docker.sock"),
            "/usr/bin/podman" => Ok(ExecOutput { exit_code: -1, ..Default::default() }),
            "/usr/bin/crictl" => fails("level=fatal msg=\"validate service connection: code = Unavailable desc = dial unix\""),
            _ => Err(HostError::NotFound),
        }
        },
        0,
    );
    let got: Vec<_> = items
        .iter()
        .map(|i| {
            (
                i["status"].as_str().unwrap(),
                i["message"].as_str().unwrap(),
            )
        })
        .collect();
    assert_eq!(got[0], ("denied", "permission denied while trying to connect to the docker API at unix:///var/run/docker.sock"));
    assert_eq!(got[1], ("error", "no answer within 10 seconds"));
    assert_eq!(got[2].0, "stopped");
}

fn many(n: usize) -> Vec<String> {
    (0..n).map(|i| format!("{i:064x}")).collect()
}

fn docs(ids: &[String]) -> String {
    let doc = |id: &String| json!({"Id": id, "Name": "/c"});
    serde_json::to_string(
        &ids.iter()
            .filter(|a| valid_id(a))
            .map(doc)
            .collect::<Vec<_>>(),
    )
    .unwrap()
}

#[test]
fn pages_miss_nothing_and_repeat_nothing() {
    for max_items in [1, 7, 0] {
        let (items, pages, asked) = run(
            |cmd, args| match (cmd, args[0].as_str()) {
                ("/usr/bin/docker", "info") => ok("\"1\" null"),
                ("/usr/bin/docker", "ps") => {
                    ok(&many(53).into_iter().rev().collect::<Vec<_>>().join("\n"))
                }
                ("/usr/bin/docker", "inspect") => ok(&docs(args)),
                ("/usr/bin/docker", "image") => fails("broken"),
                _ => Err(HostError::NotFound),
            },
            max_items,
        );
        let got: Vec<_> = of(&items, "container")
            .iter()
            .map(|c| c["id"].as_str().unwrap().to_string())
            .collect();
        assert_eq!(got, many(53));
        assert!(pages >= 3);
        assert_eq!(of(&items, "runtime").len(), 3);
        assert_eq!(
            of(&items, "warning")[0]["message"],
            "the images could not be listed: broken"
        );
        assert!(asked.iter().all(|a| a.split(' ').count() <= 4 + BATCH));
    }
}

// Each command may take ten seconds, and the server gives a page forty.
#[test]
fn a_page_has_three_commands_at_most() {
    let commands = Fake {
        answer: |_: &str, args: &[String]| match (args[0].as_str(), second(args)) {
            ("info", _) => ok("\"1\" null"),
            ("ps", _) | (_, "ls") => ok(&many(2).join("\n")),
            _ => ok(&docs(args)),
        },
        asked: RefCell::default(),
    };
    let mut req = Request::default();
    let mut counts = Vec::new();
    while counts.len() < 4 {
        req.cursor = collect(&docker_runs(), &commands, &req)
            .unwrap()
            .next_cursor;
        counts.push(commands.asked.take().len());
    }
    assert_eq!(counts, [3, 2, 3, 2], "of docker, then of podman");
}

#[test]
fn one_bad_container_does_not_hide_the_others() {
    let list = many(5);
    let mut listed = list.clone();
    listed.push("--privileged".into());
    let (items, _, asked) = run(
        |cmd, args| match (cmd, args[0].as_str()) {
            ("/usr/bin/docker", "info") => ok("\"1\" null"),
            ("/usr/bin/docker", "ps") => ok(&listed.join("\n")),
            // All at once is too long, of which the end is kept.
            ("/usr/bin/docker", "inspect") if args.len() > 4 => Ok(ExecOutput {
                stdout: "\"}]".into(),
                stdout_truncated: true,
                ..Default::default()
            }),
            ("/usr/bin/docker", "inspect") if args[3] == list[1] => {
                fails("error: no such object: 1")
            }
            ("/usr/bin/docker", "inspect") if args[3] == list[2] => Ok(ExecOutput {
                stdout: "\"}]".into(),
                stdout_truncated: true,
                ..Default::default()
            }),
            ("/usr/bin/docker", "inspect") => ok(&docs(args)),
            ("/usr/bin/docker", "image") => ok(""),
            _ => Err(HostError::NotFound),
        },
        0,
    );
    let got: Vec<_> = of(&items, "container")
        .iter()
        .map(|c| c["id"].as_str().unwrap().to_string())
        .collect();
    assert_eq!(got, [0, 3, 4].map(|i| list[i].clone()));
    let told: Vec<_> = of(&items, "warning")
        .iter()
        .map(|w| w["message"].as_str().unwrap().to_string())
        .collect();
    assert_eq!(
        told,
        [
            "not inspected: its ID is not 64 hex digits",
            "not inspected: the answer is over 8 MiB"
        ]
    );
    assert!(
        asked.iter().all(|a| !a.contains("--privileged")),
        "{asked:?}"
    );
}

// A cursor is the caller's text: it only says where to go on.
#[test]
fn a_cursor_never_becomes_an_argument() {
    let commands = Fake {
        answer: |cmd: &str, args: &[String]| match (cmd, args[0].as_str()) {
            ("/usr/bin/docker", "ps") => ok(T1),
            ("/usr/bin/docker", "inspect") => ok(DOCKER),
            ("/usr/bin/docker", _) => ok("\"1\" null"),
            _ => Err(HostError::NotFound),
        },
        asked: RefCell::default(),
    };
    for after in ["--rm", "../x", "$(id)"] {
        let cursor = json!({"runtime": 0, "phase": "Containers", "after": after}).to_string();
        let page = collect(
            &docker_runs(),
            &commands,
            &Request {
                cursor,
                ..Default::default()
            },
        )
        .unwrap();
        assert!(!page.items.is_empty());
    }
    assert!(commands
        .asked
        .borrow()
        .iter()
        .all(|a| !a.contains("--rm") && !a.contains("..") && !a.contains('$')));
    let out_of_range = Request {
        cursor: r#"{"runtime": 99, "phase": "Images", "after": ""}"#.into(),
        ..Default::default()
    };
    assert!(
        collect(&docker_runs(), &commands, &out_of_range)
            .unwrap()
            .done
    );
}

/// asked_docker collects on a host, whose docker command has this version,
/// and returns what became of Docker and the commands that ran.
fn asked_docker(host: &FakeHost, version: &str) -> (Value, Vec<String>) {
    let (items, _, asked) = run_on(
        host,
        |cmd, args| match (cmd, args[0].as_str()) {
            ("/usr/bin/docker", "--version") => ok(version),
            ("/usr/bin/docker", "info") => ok("\"1\" null"),
            ("/usr/bin/docker", _) => ok(""),
            _ => Err(HostError::NotFound),
        },
        0,
    );
    let docker = asked.into_iter().filter(|a| a.contains("/usr/bin/docker"));
    (items[0].clone(), docker.collect())
}

const DOCKER_VERSION: &str = "Docker version 29.10.1, build abc\n";

// systemd starts Docker for whoever connects, so nothing may.
#[test]
fn docker_is_not_started() {
    let none = "/run/docker.pid: no such file; ";
    for (host, why) in [
        (empty_host(), none),
        (
            empty_host().file("/run/docker.pid", "7"),
            "/run/docker.pid: process 7 does not run; ",
        ),
        (
            docker_runs().file("/proc/7/comm", "nginx\n"),
            "/run/docker.pid: process 7 is another program; ",
        ),
        (
            empty_host().file("/run/docker.pid", "../1"),
            "/run/docker.pid: no process ID in it; ",
        ),
        (
            empty_host().error("/run/docker.pid", HostError::PermissionDenied),
            "/run/docker.pid: permission denied; ",
        ),
    ] {
        let (docker, asked) = asked_docker(&host, DOCKER_VERSION);
        assert_eq!(docker["status"], "stopped");
        let want = format!("not asked, as that could start it: no running dockerd found ({why}/var/snap/docker/current/run/docker.pid: no such file)");
        assert_eq!(docker["message"], want);
        assert_eq!(asked, ["/usr/bin/docker --version"]);
    }

    let snap = empty_host()
        .file("/var/snap/docker/current/run/docker.pid", "7\n")
        .file("/proc/7/comm", "dockerd\n");
    assert_eq!(asked_docker(&snap, DOCKER_VERSION).0["status"], "ok");

    // podman-docker has no dockerd, and is not Docker stopped.
    let (docker, _) = asked_docker(&empty_host(), "podman version 4.9.3\n");
    assert_eq!(
        (&docker["status"], &docker["message"]),
        (
            &json!("missing"),
            &json!("the docker command here runs podman")
        )
    );
}

#[test]
fn docker_that_stops_meanwhile_is_not_started() {
    let host = docker_runs();
    let stopped = RefCell::new(false);
    struct Stopping<'a>(&'a FakeHost, &'a RefCell<bool>);
    impl Host for Stopping<'_> {
        fn stat(&self, p: &str) -> Result<collector::host::Stat, HostError> {
            self.0.stat(p)
        }
        fn list(
            &self,
            p: &str,
            max: usize,
        ) -> Result<(Vec<collector::host::DirEntry>, bool), HostError> {
            self.0.list(p, max)
        }
        fn read_range(&self, p: &str, at: u64, n: usize) -> Result<(Vec<u8>, bool), HostError> {
            match *self.1.borrow() {
                true => Err(HostError::NotFound),
                false => self.0.read_range(p, at, n),
            }
        }
        fn readlink(&self, p: &str) -> Result<String, HostError> {
            self.0.readlink(p)
        }
    }
    let commands = Fake {
        answer: |cmd: &str, args: &[String]| match (cmd, args[0].as_str()) {
            ("/usr/bin/docker", "info") => ok("\"1\" null"),
            ("/usr/bin/docker", "ps") => {
                *stopped.borrow_mut() = true;
                ok(T1)
            }
            ("/usr/bin/docker", "--version") => ok(DOCKER_VERSION),
            ("/usr/bin/docker", _) => panic!("{args:?} would start Docker"),
            _ => Err(HostError::NotFound),
        },
        asked: RefCell::default(),
    };
    let host = Stopping(&host, &stopped);
    let first = collect(&host, &commands, &Request::default()).unwrap();
    let asked = commands.asked.borrow().len();
    assert_eq!(asked, 4, "info, ps, inspect and --version");
    let cursor = first.next_cursor;
    let second = Request {
        cursor,
        ..Default::default()
    };
    let second = collect(&host, &commands, &second).unwrap();
    let items = first.items.iter().chain(&second.items);
    let items: Vec<_> = items.map(|i| serde_json::to_value(i).unwrap()).collect();
    let warnings: Vec<_> = items
        .iter()
        .filter(|i| i["item"] == "warning")
        .map(|w| w["message"].as_str().unwrap())
        .collect();
    assert!(warnings[0].starts_with("not inspected: not asked, as that could start it"));
    assert!(warnings[1].starts_with("the images could not be listed: not asked"));
}

// cri-dockerd asks Docker, and systemd starts it for whoever connects.
#[test]
fn crictl_does_not_reach_docker() {
    let config = |text: &str| empty_host().file("/etc/crictl.yaml", text);
    let sock = "/run/cri-dockerd.sock";
    let containerd = "runtime-endpoint: unix:///run/containerd/containerd.sock\n";
    for (host, asks) in [
        (empty_host(), true),
        (empty_host().file(sock, "x"), false),
        (config(containerd).file(sock, "x"), true),
        (config("runtime-endpoint: \"\"\n").file(sock, "x"), false),
        (config("# docker\ntimeout: 2\n"), true),
        (
            config("runtime-endpoint: unix:///run/cri-dockerd.sock\n"),
            false,
        ),
        (
            config(&format!(
                "{containerd}image-endpoint: \"unix:///var/run/cri-dockerd.sock\"\n"
            )),
            false,
        ),
    ] {
        let (items, _, asked) = run_on(
            &host,
            |cmd, args| match (cmd, args[0].as_str()) {
                ("/usr/bin/crictl", "version") => ok("RuntimeName:  containerd\n"),
                ("/usr/bin/crictl", _) => ok(""),
                _ => Err(HostError::NotFound),
            },
            0,
        );
        assert_eq!(items[2]["status"], if asks { "ok" } else { "missing" });
        let connects = asked
            .iter()
            .any(|a| a.starts_with("/usr/bin/crictl") && !a.ends_with("--version"));
        assert_eq!(connects, asks, "{asked:?}");
    }
}

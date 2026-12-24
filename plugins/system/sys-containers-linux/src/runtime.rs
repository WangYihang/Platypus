//! The commands this plugin runs. All of them only read, and all of their
//! arguments are constants below, but for the IDs of containers and images,
//! which valid_id checks.

use crate::awake::Asker;
use collector::host::{ExecOutput, HostError};
use collector::text::clean;
use serde::Serialize;

pub trait Commands {
    fn exec(&self, command: &str, args: &[String]) -> Result<ExecOutput, HostError>;
}

/// The whole environment of a command. Without the agent's own variables,
/// DOCKER_HOST, DOCKER_CONTEXT or CONTAINER_HOST cannot point it at another
/// machine.
pub const ENV: [(&str, &str); 3] = [
    ("LC_ALL", "C"),
    (
        "PATH",
        "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
    ),
    ("DOCKER_HOST", "unix:///var/run/docker.sock"),
];
pub const TIMEOUT_MS: u32 = 10_000;
pub const MAX_OUTPUT: usize = 8 << 20;

#[derive(Clone, Copy, PartialEq, Debug)]
pub enum Runtime {
    Docker,
    Podman,
    Cri,
}

pub const RUNTIMES: [Runtime; 3] = [Runtime::Docker, Runtime::Podman, Runtime::Cri];

/// What is asked of a runtime.
#[derive(Clone, Copy, PartialEq, Debug)]
pub enum Ask {
    /// The version of the command itself, which connects to nothing.
    Command,
    Version,
    /// The ID of every container, stopped ones too.
    Containers,
    /// Everything about the containers with the IDs that follow.
    InspectContainers,
    /// The ID of every image, but for crictl, which says all there is.
    Images,
    InspectImages,
}

impl Runtime {
    pub fn name(self) -> &'static str {
        match self {
            Self::Docker => "docker",
            Self::Podman => "podman",
            Self::Cri => "cri",
        }
    }

    pub fn command(self) -> &'static str {
        match self {
            Self::Docker => "docker",
            Self::Podman => "podman",
            Self::Cri => "crictl",
        }
    }

    /// Where the command may be, as in the manifest.
    fn paths(self) -> &'static [&'static str] {
        match self {
            Self::Docker => &[
                "/usr/bin/docker",
                "/usr/local/bin/docker",
                "/snap/bin/docker",
            ],
            Self::Podman => &["/usr/bin/podman", "/usr/local/bin/podman"],
            Self::Cri => &["/usr/bin/crictl", "/usr/local/bin/crictl"],
        }
    }

    fn args(self, ask: Ask) -> &'static [&'static str] {
        match (self, ask) {
            (_, Ask::Command) => &["--version"],
            (Self::Docker, Ask::Version) => &[
                "info",
                "--format",
                "{{json .ServerVersion}} {{json .Warnings}}",
            ],
            (Self::Podman, Ask::Version) => &[
                "info",
                "--format",
                "{{json .Version.Version}} {{json .Host.Security.Rootless}}",
            ],
            (Self::Cri, Ask::Version) => &["version"],
            (Self::Docker | Self::Podman, Ask::Containers) => {
                &["ps", "--all", "--quiet", "--no-trunc"]
            }
            (Self::Cri, Ask::Containers) => &["ps", "--all", "--quiet", "--no-trunc"],
            (Self::Docker | Self::Podman, Ask::InspectContainers) => {
                &["inspect", "--type", "container"]
            }
            (Self::Cri, Ask::InspectContainers) => &["inspect", "--output", "json"],
            (Self::Docker | Self::Podman, Ask::Images) => &["image", "ls", "--quiet", "--no-trunc"],
            (Self::Cri, Ask::Images | Ask::InspectImages) => &["images", "--output", "json"],
            (Self::Docker | Self::Podman, Ask::InspectImages) => &["image", "inspect"],
        }
    }

    /// run asks the runtime. ids are for the two Inspect questions.
    pub fn run(self, asker: &Asker, ask: Ask, ids: &[&str]) -> Result<ExecOutput, Failure> {
        if let Err(asleep) = asker.may_ask(self) {
            // It may not even be installed.
            let out = self.exec(asker.commands, Ask::Command, &[])?;
            return Err(match out.stdout.starts_with("podman") {
                true => Failure::new(Status::Missing, RUNS_PODMAN),
                false => asleep,
            });
        }
        self.exec(asker.commands, ask, ids)
    }

    fn exec(self, commands: &dyn Commands, ask: Ask, ids: &[&str]) -> Result<ExecOutput, Failure> {
        let mut args: Vec<String> = self.args(ask).iter().map(|a| a.to_string()).collect();
        args.extend(
            ids.iter()
                .filter(|id| valid_id(id))
                .map(|id| id.to_string()),
        );
        for path in self.paths() {
            match commands.exec(path, &args) {
                Err(HostError::NotFound) => {}
                Err(HostError::PermissionDenied) => {
                    return Err(Failure::new(
                        Status::Denied,
                        "the agent's user may not run it",
                    ))
                }
                Err(e) => return Err(Failure::new(Status::Error, &e.message())),
                Ok(out) => return Ok(out),
            }
        }
        let msg = format!(
            "no {} command in {}",
            self.command(),
            self.paths().join(" or ")
        );
        Err(Failure::new(Status::Missing, &msg))
    }
}

/// valid_id is the only way for collected text to become an argument: 64
/// lowercase hex digits, for an image with "sha256:" before them.
pub fn valid_id(id: &str) -> bool {
    let hex = id.strip_prefix("sha256:").unwrap_or(id);
    hex.len() == 64 && hex.bytes().all(|b| matches!(b, b'0'..=b'9' | b'a'..=b'f'))
}

/// podman-docker installs a docker command that runs podman.
const RUNS_PODMAN: &str = "the docker command here runs podman";

#[derive(Serialize, Clone, Copy, PartialEq, Debug)]
#[serde(rename_all = "snake_case")]
pub enum Status {
    Ok,
    /// Not on this host.
    Missing,
    /// Its service does not answer.
    Stopped,
    /// The agent's user may not ask it.
    Denied,
    Error,
}

#[derive(Debug, PartialEq, Clone)]
pub struct Failure {
    pub status: Status,
    pub message: String,
    pub timed_out: bool,
}

impl Failure {
    pub fn new(status: Status, message: &str) -> Self {
        Failure {
            status,
            message: clean(message.trim(), 300),
            timed_out: false,
        }
    }

    /// of says why a command failed, from what it printed.
    pub fn of(out: &ExecOutput) -> Self {
        if out.exit_code == -1 {
            let mut f = Self::new(Status::Error, "no answer within 10 seconds");
            f.timed_out = true;
            return f;
        }
        let last = out.stderr.lines().rev().find(|l| !l.trim().is_empty());
        let last = last.unwrap_or("it failed without a message");
        // crictl logs in key=value pairs.
        let message = match last.split_once(" msg=\"") {
            Some((_, m)) => m.strip_suffix('"').unwrap_or(m).replace("\\\"", "\""),
            None => last.to_string(),
        };
        let all = out.stderr.to_ascii_lowercase();
        let has = |texts: &[&str]| texts.iter().any(|t| all.contains(t));
        if has(&["emulate docker cli using podman", "can't evaluate field"]) {
            return Self::new(Status::Missing, RUNS_PODMAN);
        }
        let status = if has(&["permission denied"]) {
            Status::Denied
        } else if has(&[
            "connect",
            "connection",
            "daemon running",
            "code = unavailable",
        ]) {
            Status::Stopped
        } else {
            Status::Error
        };
        Self::new(status, &message)
    }
}

/// gone says that what was asked about was removed since it was listed.
pub fn gone(out: &ExecOutput) -> bool {
    let err = out.stderr.to_ascii_lowercase();
    ["no such", "not found", "notfound"]
        .iter()
        .any(|t| err.contains(t))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn failed(stderr: &str) -> Failure {
        Failure::of(&ExecOutput {
            exit_code: 1,
            stderr: stderr.into(),
            ..Default::default()
        })
    }

    #[test]
    fn only_ids_become_arguments() {
        let hex = "a".repeat(64);
        assert!(valid_id(&hex) && valid_id(&format!("sha256:{hex}")));
        for bad in [
            "",
            "a",
            "--help",
            &"g".repeat(64),
            &"A".repeat(64),
            &format!("{hex}\n"),
            &format!("{hex} -f"),
            &format!("-{}", &hex[1..]),
            &format!("sha512:{hex}"),
            &format!("sha256:sha256:{hex}"),
        ] {
            assert!(!valid_id(bad), "{bad:?}");
        }
    }

    #[test]
    fn nothing_but_reading() {
        let reads = [
            "--version",
            "info",
            "version",
            "ps",
            "inspect",
            "image",
            "images",
        ];
        for r in RUNTIMES {
            for ask in [
                Ask::Command,
                Ask::Version,
                Ask::Containers,
                Ask::InspectContainers,
                Ask::Images,
                Ask::InspectImages,
            ] {
                let args = r.args(ask);
                assert!(reads.contains(&args[0]), "{args:?}");
                assert!(
                    args[0] != "image" || ["ls", "inspect"].contains(&args[1]),
                    "{args:?}"
                );
            }
        }
    }

    // What docker 29, podman 4.9 and crictl 1.35 print.
    #[test]
    fn reasons() {
        let f = failed("failed to connect to the docker API at unix:///var/run/docker.sock; check if the path is correct and if the daemon is running: dial unix /var/run/docker.sock: connect: no such file or directory\n");
        assert_eq!(f.status, Status::Stopped);
        assert_eq!(failed("Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?").status, Status::Stopped);
        assert_eq!(failed("permission denied while trying to connect to the docker API at unix:///var/run/docker.sock").status, Status::Denied);
        let f = failed("time=\"2026-12-22T08:48:56Z\" level=warning msg=\"Config \\\"/etc/crictl.yaml\\\" does not exist\"\ntime=\"2026-12-22T08:48:56Z\" level=fatal msg=\"validate service connection: rpc error: code = Unavailable desc = connection error: desc = \\\"transport: dial unix /nope\\\"\"");
        assert_eq!(f.status, Status::Stopped);
        assert_eq!(f.message, "validate service connection: rpc error: code = Unavailable desc = connection error: desc = \"transport: dial unix /nope\"");
        assert_eq!(failed("Error: command required for rootless mode with multiple IDs: exec: \"newuidmap\": executable file not found in $PATH").status, Status::Error);
        assert_eq!(failed("Emulate Docker CLI using podman. Create /etc/containers/nodocker to quiet msg.\nError: template").status, Status::Missing);
        let killed = Failure::of(&ExecOutput {
            exit_code: -1,
            ..Default::default()
        });
        assert!(killed.timed_out && killed.status == Status::Error);
    }
}

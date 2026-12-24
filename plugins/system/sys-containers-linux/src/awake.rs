//! Asking must not start anything. systemd listens on Docker's socket while
//! Docker is stopped and starts it for whoever connects, and Docker then
//! starts the containers that restart always. So a command that connects
//! runs only when its service does already.
//!
//! podman asks no service, and nothing listens for containerd or CRI-O.
//! crictl falls back to cri-dockerd, which asks Docker and has such a
//! socket too.

use crate::runtime::{Commands, Failure, Runtime, Status};
use collector::host::{Host, HostError};

/// Where dockerd writes its process ID: by default, and as a snap.
const PID_FILES: [&str; 2] = ["/run/docker.pid", "/var/snap/docker/current/run/docker.pid"];
const CRICTL_CONFIG: &str = "/etc/crictl.yaml";
const CRI_DOCKERD: &str = "/run/cri-dockerd.sock";

pub struct Asker<'a> {
    pub host: &'a dyn Host,
    pub commands: &'a dyn Commands,
}

impl Asker<'_> {
    /// may_ask is checked before every command: the service can stop while
    /// it is being asked.
    pub fn may_ask(&self, runtime: Runtime) -> Result<(), Failure> {
        match runtime {
            Runtime::Docker => self.docker_runs(),
            Runtime::Podman => Ok(()),
            Runtime::Cri => self.crictl_leaves_docker_alone(),
        }
    }

    fn docker_runs(&self) -> Result<(), Failure> {
        let mut looked = Vec::new();
        for path in PID_FILES {
            match self.dockerd(path) {
                Ok(()) => return Ok(()),
                Err(why) => looked.push(format!("{path}: {why}")),
            }
        }
        let msg = format!(
            "not asked, as that could start it: no running dockerd found ({})",
            looked.join("; ")
        );
        Err(Failure::new(Status::Stopped, &msg))
    }

    /// dockerd says why the process that a file names is not Docker's. The
    /// file stays behind when Docker is killed, and the ID is used again.
    fn dockerd(&self, pid_file: &str) -> Result<(), String> {
        let text = self.text(pid_file).map_err(|e| e.message())?;
        let pid: u32 = text.trim().parse().map_err(|_| "no process ID in it")?;
        match self.text(&format!("/proc/{pid}/comm")) {
            Ok(name) if name.trim() == "dockerd" => Ok(()),
            Ok(_) => Err(format!("process {pid} is another program")),
            Err(HostError::NotFound) => Err(format!("process {pid} does not run")),
            Err(e) => Err(format!("process {pid}: {}", e.message())),
        }
    }

    /// Without an endpoint in its configuration, crictl tries containerd,
    /// CRI-O and then cri-dockerd.
    fn crictl_leaves_docker_alone(&self) -> Result<(), Failure> {
        let config = self.text(CRICTL_CONFIG).unwrap_or_default();
        let lines = || {
            config
                .lines()
                .map(str::trim)
                .filter(|l| !l.starts_with('#'))
        };
        let named = lines()
            .filter_map(|l| l.strip_prefix("runtime-endpoint:"))
            .any(|v| !v.trim().trim_matches(['"', '\'']).is_empty());
        let docker = match named {
            true => lines().any(|l| l.contains("docker")),
            false => !matches!(self.host.stat(CRI_DOCKERD), Err(HostError::NotFound)),
        };
        if !docker {
            return Ok(());
        }
        let msg = "not asked: crictl leads to cri-dockerd here, whose containers are Docker's. For another service, set runtime-endpoint in /etc/crictl.yaml";
        Err(Failure::new(Status::Missing, msg))
    }

    /// The start of a small file.
    fn text(&self, path: &str) -> Result<String, HostError> {
        let (bytes, _) = self.host.read_range(path, 0, 4096)?;
        Ok(String::from_utf8_lossy(&bytes).into_owned())
    }
}

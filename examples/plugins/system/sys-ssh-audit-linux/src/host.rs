//! What the collectors need from the agent: the file calls every collector
//! has, and running sshd.

pub use collector::host::*;
use serde::Deserialize;

#[derive(Debug, Clone, Default, Deserialize)]
pub struct ExecOutput {
    #[serde(default)]
    pub exit_code: i32,
    #[serde(default)]
    pub stdout: String,
    #[serde(default)]
    pub stderr: String,
    #[serde(default)]
    pub stdout_truncated: bool,
}

pub trait Host: collector::host::Host {
    fn exec(&self, command: &str, args: &[String]) -> Result<ExecOutput, HostError>;
}

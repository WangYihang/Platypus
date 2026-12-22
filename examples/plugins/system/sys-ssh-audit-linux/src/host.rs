//! What the collectors need from the agent: the file calls every collector
//! has, and running sshd.

pub use collector::host::*;

pub trait Host: collector::host::Host {
    fn exec(&self, command: &str, args: &[String]) -> Result<ExecOutput, HostError>;
}

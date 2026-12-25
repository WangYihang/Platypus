//! Programs and a host for the tests.

use collector::fake::{allowed, FakeHost};
use collector::host::{ExecOutput, HostError};
use report::FixedCommands;

/// Answers by the name of a command; the program of all others does not exist.
#[derive(Default)]
pub struct Programs {
    pub answers: Vec<(&'static str, i32, &'static str, &'static str)>,
}

impl Programs {
    pub fn new(answers: &[(&'static str, i32, &'static str, &'static str)]) -> Self {
        Programs {
            answers: answers.to_vec(),
        }
    }
}

impl FixedCommands for Programs {
    fn command(&self, name: &str) -> Result<ExecOutput, HostError> {
        let manifest = include_str!("../plugin.yaml");
        assert!(manifest.contains(&format!("- name: {name}\n")), "{name}");
        let answer = self.answers.iter().find(|a| a.0 == name);
        let (_, exit_code, stdout, stderr) = answer.ok_or(HostError::NotFound)?;
        Ok(ExecOutput {
            exit_code: *exit_code,
            stdout: stdout.to_string(),
            stderr: stderr.to_string(),
            ..Default::default()
        })
    }
}

pub fn host(running: &[&str]) -> FakeHost {
    let host = FakeHost::new(|p| allowed(include_str!("../plugin.yaml"), p));
    running.iter().enumerate().fold(host, |h, (i, name)| {
        h.file(&format!("/proc/{}/comm", i + 1), &format!("{name}\n"))
    })
}

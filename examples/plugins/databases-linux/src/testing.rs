//! Programs and a host for the tests.

use collector::fake::{allowed, FakeHost};
use collector::host::{ExecOutput, HostError};
use report::Commands;
use std::cell::RefCell;

/// Answers by a part of the command line; all others do not exist.
#[derive(Default)]
pub struct Programs {
    pub answers: Vec<(&'static str, i32, &'static str, &'static str)>,
    pub asked: RefCell<Vec<String>>,
}

impl Programs {
    pub fn new(answers: &[(&'static str, i32, &'static str, &'static str)]) -> Self {
        Programs {
            answers: answers.to_vec(),
            asked: RefCell::default(),
        }
    }
}

impl Commands for Programs {
    fn exec(&self, command: &str, args: &[&str]) -> Result<ExecOutput, HostError> {
        let line = format!("{command} {}", args.join(" "));
        let answer = self.answers.iter().find(|a| line.contains(a.0));
        self.asked.borrow_mut().push(line.clone());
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

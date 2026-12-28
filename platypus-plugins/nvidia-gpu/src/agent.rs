//! Runs a command line of plugin.yaml by its name (`host_command`), and says in
//! plain words why it did not run.

use serde::Deserialize;

#[derive(Deserialize, Default, Clone)]
#[serde(default)]
pub struct Output {
    pub exit_code: i32,
    pub stdout: String,
    pub stderr: String,
    pub stdout_truncated: bool,
}

impl Output {
    /// The agent ends a command at its time limit and keeps what it wrote.
    pub fn timed_out(&self) -> bool {
        self.stderr.contains("timed out after")
    }
}

#[derive(Deserialize)]
struct Answer {
    ok: bool,
    #[serde(default)]
    data: Output,
    #[serde(default)]
    error: String,
}

pub fn decode(answer: &str) -> Result<Output, String> {
    let answer: Answer = serde_json::from_str(answer).map_err(|e| e.to_string())?;
    if answer.ok {
        Ok(answer.data)
    } else {
        Err(answer.error)
    }
}

pub fn not_run(program: &str, error: &str) -> String {
    let has = |part| error.contains(part);
    if has("no such file") {
        format!("{program} is not installed on this host.")
    } else if has("cannot_switch_user") {
        format!("The agent does not run as root, and {program} answers only root.")
    } else if has("unsafe_program") {
        format!(
            "Not started: others than root can change {program} or a directory on the way to it."
        )
    } else if has("capability_denied") {
        "The permission to run fixed commands was not granted.".into()
    } else {
        format!("{program} could not be started: {}", clean(error, 200))
    }
}

/// Text of the host without control characters, and not longer than max.
pub fn clean(text: &str, max: usize) -> String {
    text.trim()
        .chars()
        .filter(|c| !c.is_control())
        .take(max)
        .collect()
}

#[cfg(target_arch = "wasm32")]
mod host {
    use extism_pdk::*;

    #[host_fn("platypus")]
    extern "ExtismHost" {
        fn host_command(name: String) -> String;
    }

    pub fn command(name: &str) -> Result<super::Output, String> {
        let answer = unsafe { host_command(name.into()) }.map_err(|e| e.to_string())?;
        super::decode(&answer)
    }
}
#[cfg(target_arch = "wasm32")]
pub use host::command;

//! What both plugins need of the agent and the page: a command line of
//! plugin.yaml run by its name (`host_command`), why it did not run, and the
//! language of the page.

use serde::Deserialize;
use std::collections::BTreeMap;

/// The page asks with `{"lang": "zh"}`, before Platypus 2.10.0 with `{}`.
#[derive(Clone, Copy, Default, Debug, PartialEq)]
pub enum Lang {
    #[default]
    NotAsked,
    English,
    Chinese,
}

/// Headings by the key they are for. The page shows them in place of the key.
pub type Labels = BTreeMap<&'static str, &'static str>;

impl Lang {
    pub fn of(request: &str) -> Self {
        #[derive(Deserialize)]
        struct Request {
            lang: String,
        }
        match serde_json::from_str::<Request>(request) {
            Ok(r) if r.lang == "zh" => Self::Chinese,
            Ok(_) => Self::English,
            Err(_) => Self::NotAsked,
        }
    }

    pub fn say(self, english: impl Into<String>, chinese: impl Into<String>) -> String {
        if self == Self::Chinese {
            chinese.into()
        } else {
            english.into()
        }
    }

    /// From rows of key, English and Chinese. An older page would show them as data.
    pub fn labels(self, rows: &[(&'static str, &'static str, &'static str)]) -> Option<Labels> {
        let pick = |&(key, en, zh)| (key, if self == Self::Chinese { zh } else { en });
        (self != Self::NotAsked).then(|| rows.iter().map(pick).collect())
    }
}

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

pub fn not_run(lang: Lang, program: &str, error: &str) -> String {
    let has = |part| error.contains(part);
    if has("no such file") {
        lang.say(
            format!("{program} is not installed on this host."),
            format!("这台主机没有安装 {program}。"),
        )
    } else if has("cannot_switch_user") {
        lang.say(
            format!("The agent does not run as root, and {program} answers only root."),
            format!("agent 不是以 root 身份运行，而 {program} 只响应 root。"),
        )
    } else if has("unsafe_program") {
        lang.say(
            format!("Not started: others than root can change {program} or a directory on the way to it."),
            format!("没有运行：root 以外的用户可以修改 {program} 或它所在的目录。"),
        )
    } else if has("capability_denied") {
        lang.say(
            "The permission to run fixed commands was not granted.",
            "没有授予运行固定命令的权限。",
        )
    } else {
        let error = clean(error, 200);
        lang.say(
            format!("{program} could not be started: {error}"),
            format!("无法运行 {program}：{error}"),
        )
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

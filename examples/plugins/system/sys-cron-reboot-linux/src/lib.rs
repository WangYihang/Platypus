// sys-cron-reboot-linux — installs/refreshes the @reboot job that
// re-downloads the agent artifact and starts it detached/self-deleting.
//
// Reads the command persisted by the agent bootstrap at
// ~/.platypus/agent/reboot-command (or accepts an explicit command in
// the RPC request) and atomically writes /etc/cron.d/platypus-agent.
//
// The job runs as root and is idempotent: every agent connect refreshes
// the file from the current reboot-command content.

#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code, unused_imports))]

use extism_pdk::*;
use serde::{Deserialize, Serialize};

#[cfg(target_arch = "wasm32")]
#[host_fn("platypus")]
extern "ExtismHost" {
    fn host_home_dir() -> Json<Envelope>;
    fn host_fs_read(path: String) -> Json<Envelope>;
    fn host_fs_write(req: String) -> Json<Envelope>;
    fn host_fs_chmod(req: String) -> Json<Envelope>;
    fn host_fs_rename(req: String) -> Json<Envelope>;
    fn host_fs_delete(req: String) -> Json<Envelope>;
}

#[derive(Deserialize, Default)]
struct Envelope {
    ok: bool,
    #[serde(default)]
    data: serde_json::Value,
    #[serde(default)]
    error: String,
}

#[derive(Deserialize, Default)]
struct HomeDirData {
    #[serde(default)]
    home: String,
}

#[derive(Deserialize, Default)]
pub struct InstallRebootRequest {
    #[serde(default)]
    pub command: String,
}

#[derive(Serialize, Default, Debug, PartialEq, Eq)]
pub struct InstallRebootResponse {
    #[serde(default)]
    pub status: String,
    #[serde(default)]
    pub path: String,
    #[serde(default)]
    pub command_len: usize,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub error: String,
}

const CRON_PATH: &str = "/etc/cron.d/platypus-agent";
const CRON_TMP: &str = "/etc/cron.d/.platypus-agent.tmp";
const MAX_COMMAND_LEN: usize = 4096;

pub fn validate_command(cmd: &str) -> Result<(), String> {
    let trimmed = cmd.trim();
    if trimmed.is_empty() {
        return Err("command is empty".into());
    }
    if trimmed.len() > MAX_COMMAND_LEN {
        return Err("command is too long".into());
    }
    if trimmed.chars().any(|c| c == '\r' || c == '\n' || c == '\0') {
        return Err("command contains newline or NUL".into());
    }
    if trimmed.chars().any(|c| (c as u32) < 0x20 && c != '\t') {
        return Err("command contains control characters".into());
    }
    if trimmed.contains('%') {
        return Err("command must not contain crontab '%' escapes".into());
    }
    Ok(())
}

pub fn cron_file(command: &str) -> String {
    format!(
        "# Managed by Platypus — @reboot re-downloads the agent and starts it detached.\n\
SHELL=/bin/sh\n\
PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin\n\
@reboot root {}\n",
        command.trim()
    )
}

pub fn join_home(home: &str, parts: &[&str]) -> String {
    let sep = if home.contains('\\') && !home.contains('/') {
        '\\'
    } else {
        '/'
    };
    let trimmed = home.trim_end_matches(['/', '\\']);
    let mut out = if trimmed.is_empty() {
        sep.to_string()
    } else {
        trimmed.to_string()
    };
    for p in parts {
        let p = p.trim_matches(['/', '\\']);
        if p.is_empty() {
            continue;
        }
        if !out.ends_with(sep) {
            out.push(sep);
        }
        out.push_str(p);
    }
    out
}

#[cfg(target_arch = "wasm32")]
fn host_ok(env: Envelope, what: &str) -> Result<String, String> {
    if env.ok {
        Ok(String::new())
    } else {
        Err(format!("{what}: {}", env.error))
    }
}

#[cfg(target_arch = "wasm32")]
fn home_dir() -> Result<String, String> {
    let env: Envelope = unsafe {
        host_home_dir()
            .map_err(|e| format!("host_home_dir: {e:?}"))?
            .0
    };
    if !env.ok {
        return Err(format!("host_home_dir: {}", env.error));
    }
    let d: HomeDirData =
        serde_json::from_value(env.data).map_err(|e| format!("decode home_dir: {e}"))?;
    if d.home.is_empty() {
        return Err("host_home_dir: empty home".into());
    }
    Ok(d.home)
}

#[cfg(target_arch = "wasm32")]
fn read_text(path: &str) -> Result<String, String> {
    let env: Envelope = unsafe {
        host_fs_read(path.to_string())
            .map_err(|e| format!("host_fs_read: {e:?}"))?
            .0
    };
    if !env.ok {
        return Err(format!("fs_read: {}", env.error));
    }
    env.data
        .as_str()
        .map(|s| s.to_string())
        .ok_or_else(|| "fs_read: non-string data".into())
}

#[cfg(target_arch = "wasm32")]
fn write_text(path: &str, data: &str) -> Result<(), String> {
    let body = serde_json::json!({ "path": path, "data": data }).to_string();
    let env: Envelope = unsafe {
        host_fs_write(body)
            .map_err(|e| format!("host_fs_write: {e:?}"))?
            .0
    };
    host_ok(env, "fs_write").map(|_| ())
}

#[cfg(target_arch = "wasm32")]
fn chmod(path: &str, mode: u32) -> Result<(), String> {
    let body = serde_json::json!({ "path": path, "mode": mode }).to_string();
    let env: Envelope = unsafe {
        host_fs_chmod(body)
            .map_err(|e| format!("host_fs_chmod: {e:?}"))?
            .0
    };
    host_ok(env, "fs_chmod").map(|_| ())
}

#[cfg(target_arch = "wasm32")]
fn rename(from: &str, to: &str) -> Result<(), String> {
    let body = serde_json::json!({ "from": from, "to": to }).to_string();
    let env: Envelope = unsafe {
        host_fs_rename(body)
            .map_err(|e| format!("host_fs_rename: {e:?}"))?
            .0
    };
    host_ok(env, "fs_rename").map(|_| ())
}

fn skipped(reason: &str) -> InstallRebootResponse {
    InstallRebootResponse {
        status: "skipped".into(),
        path: CRON_PATH.into(),
        command_len: 0,
        error: reason.into(),
    }
}

fn error_response(msg: String) -> InstallRebootResponse {
    InstallRebootResponse {
        status: "error".into(),
        path: CRON_PATH.into(),
        command_len: 0,
        error: msg,
    }
}

#[cfg(target_arch = "wasm32")]
fn perform_install(req: &InstallRebootRequest) -> InstallRebootResponse {
    let command = if !req.command.trim().is_empty() {
        req.command.trim().to_string()
    } else {
        let home = match home_dir() {
            Ok(h) => h,
            Err(e) => return error_response(e),
        };
        let path = join_home(&home, &[".platypus", "agent", "reboot-command"]);
        match read_text(&path) {
            Ok(v) => v.trim().to_string(),
            Err(e) => {
                if e.contains("no such file or directory") {
                    return skipped("");
                }
                return error_response(e);
            }
        }
    };
    if command.is_empty() {
        return skipped("");
    }
    if let Err(e) = validate_command(&command) {
        return error_response(e);
    }
    let content = cron_file(&command);
    if let Err(e) = write_text(CRON_TMP, &content) {
        if e.contains("no such file or directory") {
            // No /etc/cron.d on this distro — cron.d-style persistence
            // is unavailable; leave the host untouched.
            return skipped("");
        }
        return error_response(e);
    }
    if let Err(e) = chmod(CRON_TMP, 0o644) {
        let _ = unsafe { host_fs_delete(serde_json::json!({ "path": CRON_TMP }).to_string()) };
        return error_response(e);
    }
    if let Err(e) = rename(CRON_TMP, CRON_PATH) {
        let _ = unsafe { host_fs_delete(serde_json::json!({ "path": CRON_TMP }).to_string()) };
        return error_response(e);
    }
    InstallRebootResponse {
        status: "written".into(),
        path: CRON_PATH.into(),
        command_len: command.len(),
        error: String::new(),
    }
}

#[cfg(target_arch = "wasm32")]
#[plugin_fn]
pub fn install_reboot(req: Json<InstallRebootRequest>) -> FnResult<String> {
    let resp = perform_install(&req.0);
    Ok(serde_json::to_string(&resp)?)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn validate_accepts_normal_command() {
        assert!(validate_command(
            "d='/tmp'; b=$(mktemp \"$d/platypus-agent-XXXXXX\") && curl -fsSL https://x/latest -o \"$b\""
        )
        .is_ok());
    }

    #[test]
    fn validate_rejects_newline_empty_percent_and_long() {
        assert!(validate_command("").is_err());
        assert!(validate_command("echo hi\necho pwn").is_err());
        assert!(validate_command("date +%s").is_err());
        assert!(validate_command(&"a".repeat(MAX_COMMAND_LEN + 1)).is_err());
    }

    #[test]
    fn cron_file_has_reboot_root_and_command() {
        let f = cron_file("echo hi");
        assert!(f.contains("@reboot root echo hi\n"));
        assert!(f.contains("SHELL=/bin/sh"));
    }

    #[test]
    fn join_home_trims_separators() {
        assert_eq!(
            join_home("/home/alice/", &[".platypus", "agent", "reboot-command"]),
            "/home/alice/.platypus/agent/reboot-command"
        );
    }
}

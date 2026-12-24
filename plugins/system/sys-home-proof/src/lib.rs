// sys-home-proof — writes the server-issued control proof for a host.
//
// The plugin resolves the agent user's home directory through the
// host_home_dir host function (wasi has no reliable notion of the
// agent process's user home), then writes
//
//   <home>/.platypus/proof.json
//
// with mode 0600 inside a mode-0700 directory. The write is atomic:
// the JSON goes to a temporary file in the same directory and is then
// renamed over proof.json.
//
// Capabilities required (declared in plugin.yaml):
//   fs.write with paths=["~/.platypus"] — the agent expands `~`
//     against the resolved home directory and refuses symlink escapes.
//   sysinfo — gates host_home_dir.

// The plugin entry points and host calls only exist on wasm32, so a
// native `cargo test` build sees everything they use as dead code.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code, unused_imports))]

use extism_pdk::*;
use serde::{Deserialize, Serialize};

#[cfg(target_arch = "wasm32")]
#[host_fn("platypus")]
extern "ExtismHost" {
    fn host_home_dir() -> Json<Envelope>;
    fn host_fs_mkdir(req: String) -> Json<Envelope>;
    fn host_fs_chmod(req: String) -> Json<Envelope>;
    fn host_fs_write(req: String) -> Json<Envelope>;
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

#[derive(Deserialize, Default, Debug)]
pub struct WriteProofRequest {
    #[serde(default)]
    pub token: String,
    #[serde(default)]
    pub issued_at: String,
    #[serde(default)]
    pub written_at: String,
    #[serde(default)]
    pub host_id: String,
}

#[derive(Serialize, Deserialize, Default, Debug, PartialEq, Eq)]
pub struct WriteProofResponse {
    #[serde(default)]
    pub path: String,
    #[serde(default)]
    pub bytes_written: usize,
    #[serde(default)]
    pub status: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub error: String,
}

#[derive(Serialize, Deserialize, Debug, PartialEq, Eq)]
struct ProofFile {
    schema: u32,
    token: String,
    issued_at: String,
    written_at: String,
    host_id: String,
}

const PROOF_SCHEMA: u32 = 1;
const DIR_MODE: u32 = 0o700;
const FILE_MODE: u32 = 0o600;
const MAX_FIELD_LEN: usize = 256;

fn is_safe_token(token: &str) -> bool {
    !token.is_empty()
        && token.len() <= MAX_FIELD_LEN
        && token
            .bytes()
            .all(|b| b.is_ascii_alphanumeric() || b == b'-' || b == b'_')
}

fn validate_text_field(name: &str, value: &str) -> Result<(), String> {
    if value.is_empty() {
        return Err(format!("{name} is required"));
    }
    if value.len() > MAX_FIELD_LEN {
        return Err(format!("{name} is too long"));
    }
    if value.chars().any(char::is_control) {
        return Err(format!("{name} contains control characters"));
    }
    Ok(())
}

fn validate_request(req: &WriteProofRequest) -> Result<(), String> {
    if !is_safe_token(&req.token) {
        return Err("invalid token: expected non-empty base64url characters".into());
    }
    validate_text_field("issued_at", &req.issued_at)?;
    validate_text_field("written_at", &req.written_at)?;
    validate_text_field("host_id", &req.host_id)?;
    Ok(())
}

fn build_proof(req: &WriteProofRequest) -> ProofFile {
    ProofFile {
        schema: PROOF_SCHEMA,
        token: req.token.clone(),
        issued_at: req.issued_at.clone(),
        written_at: req.written_at.clone(),
        host_id: req.host_id.clone(),
    }
}

fn join_home(home: &str, parts: &[&str]) -> String {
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
    for part in parts {
        if !out.ends_with(sep) {
            out.push(sep);
        }
        out.push_str(part);
    }
    out
}

fn proof_paths(home: &str) -> (String, String, String) {
    let dir = join_home(home, &[".platypus"]);
    let proof = join_home(&dir, &["proof.json"]);
    let tmp = join_home(&dir, &[".proof.json.tmp"]);
    (dir, proof, tmp)
}

fn is_already_exists(error: &str) -> bool {
    let lower = error.to_ascii_lowercase();
    lower.contains("exists") || lower.contains("already")
}

fn error_response(path: String, error: String) -> WriteProofResponse {
    WriteProofResponse {
        path,
        bytes_written: 0,
        status: "error".into(),
        error,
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
        return Err(env.error);
    }
    let data: HomeDirData =
        serde_json::from_value(env.data).map_err(|e| format!("host_home_dir decode: {e}"))?;
    if data.home.is_empty() {
        return Err("host_home_dir returned an empty home directory".into());
    }
    Ok(data.home)
}

#[cfg(target_arch = "wasm32")]
fn mkdir(path: &str, mode: u32) -> Result<(), String> {
    let body = serde_json::json!({ "path": path, "mode": mode, "mkdirs": true }).to_string();
    let env: Envelope = unsafe {
        host_fs_mkdir(body)
            .map_err(|e| format!("host_fs_mkdir: {e:?}"))?
            .0
    };
    if env.ok || is_already_exists(&env.error) {
        Ok(())
    } else {
        Err(format!("mkdir: {}", env.error))
    }
}

#[cfg(target_arch = "wasm32")]
fn chmod(path: &str, mode: u32) -> Result<(), String> {
    let body = serde_json::json!({ "path": path, "mode": mode }).to_string();
    let env: Envelope = unsafe {
        host_fs_chmod(body)
            .map_err(|e| format!("host_fs_chmod: {e:?}"))?
            .0
    };
    if env.ok {
        Ok(())
    } else {
        Err(format!("chmod: {}", env.error))
    }
}

#[cfg(target_arch = "wasm32")]
fn write_file(path: &str, data: &str) -> Result<(), String> {
    let body = serde_json::json!({ "path": path, "data": data }).to_string();
    let env: Envelope = unsafe {
        host_fs_write(body)
            .map_err(|e| format!("host_fs_write: {e:?}"))?
            .0
    };
    if env.ok {
        Ok(())
    } else {
        Err(format!("write: {}", env.error))
    }
}

#[cfg(target_arch = "wasm32")]
fn rename(from: &str, to: &str) -> Result<(), String> {
    let body = serde_json::json!({ "from": from, "to": to }).to_string();
    let env: Envelope = unsafe {
        host_fs_rename(body)
            .map_err(|e| format!("host_fs_rename: {e:?}"))?
            .0
    };
    if env.ok {
        Ok(())
    } else {
        Err(format!("rename: {}", env.error))
    }
}

#[cfg(target_arch = "wasm32")]
fn delete_file(path: &str) {
    let body = serde_json::json!({ "path": path }).to_string();
    let _ = unsafe { host_fs_delete(body) };
}

#[cfg(target_arch = "wasm32")]
fn write_atomic(tmp: &str, proof: &str, data: &str) -> Result<(), String> {
    write_file(tmp, data)?;
    if let Err(e) = chmod(tmp, FILE_MODE) {
        delete_file(tmp);
        return Err(e);
    }
    if let Err(e) = rename(tmp, proof) {
        delete_file(tmp);
        return Err(e);
    }
    Ok(())
}

#[cfg(target_arch = "wasm32")]
fn perform_write_proof(req: &WriteProofRequest) -> WriteProofResponse {
    if let Err(e) = validate_request(req) {
        return error_response(String::new(), e);
    }
    let home = match home_dir() {
        Ok(home) => home,
        Err(e) => return error_response(String::new(), e),
    };
    let (dir, proof_path, tmp_path) = proof_paths(&home);
    if let Err(e) = mkdir(&dir, DIR_MODE) {
        return error_response(proof_path, e);
    }
    if let Err(e) = chmod(&dir, DIR_MODE) {
        return error_response(proof_path, e);
    }
    let data = match serde_json::to_string(&build_proof(req)) {
        Ok(data) => data,
        Err(e) => return error_response(proof_path, format!("serialize proof: {e}")),
    };
    if let Err(e) = write_atomic(&tmp_path, &proof_path, &data) {
        return error_response(proof_path, e);
    }
    WriteProofResponse {
        path: proof_path,
        bytes_written: data.len(),
        status: "written".into(),
        error: String::new(),
    }
}

#[cfg(target_arch = "wasm32")]
#[plugin_fn]
pub fn write_proof(req: Json<WriteProofRequest>) -> FnResult<Json<WriteProofResponse>> {
    Ok(Json(perform_write_proof(&req.0)))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn sample_request() -> WriteProofRequest {
        WriteProofRequest {
            token: "AbCdEf0123456789_-xyz".into(),
            issued_at: "2026-01-02T03:04:05Z".into(),
            written_at: "2026-01-02T03:05:06Z".into(),
            host_id: "h_abc123".into(),
        }
    }

    #[test]
    fn validate_accepts_base64url_token() {
        assert!(validate_request(&sample_request()).is_ok());
    }

    #[test]
    fn validate_rejects_empty_or_unsafe_token() {
        for token in ["", "has space", "line\nbreak", "bad/+=", "slash/path"] {
            let mut req = sample_request();
            req.token = token.into();
            assert!(
                validate_request(&req).is_err(),
                "token {token:?} should be rejected"
            );
        }
    }

    #[test]
    fn validate_requires_metadata_fields() {
        for field in ["issued_at", "written_at", "host_id"] {
            let mut req = sample_request();
            match field {
                "issued_at" => req.issued_at.clear(),
                "written_at" => req.written_at.clear(),
                _ => req.host_id.clear(),
            }
            let err = validate_request(&req).unwrap_err();
            assert!(err.contains(field), "err = {err}");
        }
    }

    #[test]
    fn serialize_proof_has_expected_schema_and_fields() {
        let proof = build_proof(&sample_request());
        let json = serde_json::to_string(&proof).unwrap();
        let parsed: serde_json::Value = serde_json::from_str(&json).unwrap();
        assert_eq!(parsed["schema"], 1);
        assert_eq!(parsed["token"], "AbCdEf0123456789_-xyz");
        assert_eq!(parsed["issued_at"], "2026-01-02T03:04:05Z");
        assert_eq!(parsed["written_at"], "2026-01-02T03:05:06Z");
        assert_eq!(parsed["host_id"], "h_abc123");
        assert_eq!(parsed.as_object().unwrap().len(), 5);
    }

    #[test]
    fn proof_paths_use_platform_native_separator() {
        assert_eq!(
            proof_paths("/home/alice"),
            (
                "/home/alice/.platypus".into(),
                "/home/alice/.platypus/proof.json".into(),
                "/home/alice/.platypus/.proof.json.tmp".into()
            )
        );
        assert_eq!(
            proof_paths(r"C:\Users\alice"),
            (
                r"C:\Users\alice\.platypus".into(),
                r"C:\Users\alice\.platypus\proof.json".into(),
                r"C:\Users\alice\.platypus\.proof.json.tmp".into()
            )
        );
        assert_eq!(proof_paths("/").0, "/.platypus");
    }

    #[test]
    fn detects_existing_directory_errors() {
        assert!(is_already_exists("mkdir: mkdir /x: file exists"));
        assert!(is_already_exists("already exists"));
        assert!(!is_already_exists("permission denied"));
        assert!(!is_already_exists("path_not_in_allowlist"));
    }
}

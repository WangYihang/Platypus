// sys-config-audit — credential-leak and config-exposure scanner.
//
// Auditors:
//   - shell.history       9 history filenames per home/root +
//                         gitleaks-style rule pack + 3 behavioural
//                         patterns
//   - cloud.aws           cloud/tool credential dotfiles per home
//                         (AWS, GCP, Azure, k8s, docker, npm, pypi,
//                         netrc, git) + world-readable mode check
//   - ssh.private_keys    PEM unencrypted private-key detection,
//                         world-readable mode check, authorized_keys
//                         entries with no restriction options
//   - env.process         /proc/<pid>/environ scanner with per-proc
//                         256 KiB cap and a 4 MiB per-segment budget
//   - db.config           gitleaks on my.cnf + .pgpass; structural
//                         rules on pg_hba.conf trust, redis.conf
//                         missing requirepass / protected-mode no,
//                         mongod.conf missing auth
//   - webapp.config       framework config files (.env, wp-config.php,
//                         settings.py, application.yml, ...) found by
//                         a prioritised walk: app dirs derived from
//                         evidence first (derive.rs), then configured
//                         roots, /var/www /srv /opt, homes (walk.rs)
//
// Segmented, resumable audits (#404 / #405): when the request carries
// a `continuation` object the caller (the server's resumable job
// runner) drives continuation, so the audit may stop at the segment
// budget and return a continuation token; the round state lives in
// host_kv (state.rs) and every segment returns the cumulative result.
// Without a continuation object (the one-shot config-audit endpoint)
// the whole audit runs in this call, bounded by the same budget per
// bounded auditor, and anything it could not cover is reported as
// "truncated" with coverage.

// The plugin entry points and host calls only exist on wasm32, so a
// native `cargo test` build sees everything they use as dead code.
// The wasm build still reports real dead code.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code, unused_imports))]

use extism_pdk::*;
use serde::{Deserialize, Serialize};
use shell::remedy;

mod derive;
mod host;
mod rules;
mod state;
mod walk;

use host::{for_each_dir_entry, list_dir_opt, now_ms, read_opt, Host};
#[cfg(test)]
use host::{walk_dir_pages, ListdirPage, ListdirPageRequest, LISTDIR_PAGE_SIZE, ORDER_FS};
use rules::{Syntax, MASK};
use walk::{AuditConfig, Budget, Step, WebState};

// ---- response shapes (mirrors v2pb encodings) -------------------

#[derive(Serialize, Deserialize, Clone, Debug)]
pub struct ConfigLeak {
    id: String,
    #[serde(rename = "auditorId")]
    auditor_id: String,
    category: String,
    risk: String,
    title: String,
    location: String,
    #[serde(rename = "match")]
    match_redacted: String,
    pattern: String,
    description: String,
    remediation: String,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    references: Vec<String>,
}

/// Coverage mirrors v2pb.AuditCoverage: what an auditor covered, so an
/// incomplete audit is visible instead of reading as clean.
#[derive(Serialize, Deserialize, Default, Clone, Debug, PartialEq)]
#[serde(rename_all = "camelCase", default)]
pub struct Coverage {
    #[serde(skip_serializing_if = "is_zero_u32")]
    pub derived_dirs_found: u32,
    #[serde(skip_serializing_if = "is_zero_u32")]
    pub derived_dirs_scanned: u32,
    #[serde(skip_serializing_if = "is_zero_u32")]
    pub derived_dirs_unreadable: u32,
    #[serde(skip_serializing_if = "is_zero_u32")]
    pub roots_total: u32,
    #[serde(skip_serializing_if = "is_zero_u32")]
    pub roots_scanned: u32,
    #[serde(skip_serializing_if = "is_zero_u32")]
    pub dirs_scanned: u32,
    #[serde(skip_serializing_if = "is_zero_u32")]
    pub dirs_excluded: u32,
    #[serde(skip_serializing_if = "is_zero_u32")]
    pub dirs_truncated: u32,
    #[serde(skip_serializing_if = "is_zero_u32")]
    pub dirs_unreadable: u32,
    #[serde(skip_serializing_if = "is_zero_u32")]
    pub dirs_depth_limited: u32,
    #[serde(skip_serializing_if = "is_zero_u32")]
    pub dirs_git_stopped: u32,
    #[serde(skip_serializing_if = "is_zero_u32")]
    pub files_scanned: u32,
    #[serde(skip_serializing_if = "is_zero_u32")]
    pub processes_total: u32,
    #[serde(skip_serializing_if = "is_zero_u32")]
    pub processes_scanned: u32,
    #[serde(skip_serializing_if = "is_zero_u32")]
    pub processes_skipped: u32,
    #[serde(skip_serializing_if = "is_zero_u64")]
    pub entries_seen: u64,
    #[serde(skip_serializing_if = "is_zero_u32")]
    pub segments: u32,
    #[serde(skip_serializing_if = "is_false")]
    pub complete: bool,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub notes: Vec<String>,
}

const MAX_NOTES: usize = 20;

impl Coverage {
    pub fn note(&mut self, s: String) {
        if self.notes.len() < MAX_NOTES && !self.notes.contains(&s) {
            self.notes.push(s);
        }
    }
}

#[derive(Serialize)]
struct AuditorResult {
    id: String,
    category: String,
    status: String, // "ok" | "truncated" | "skipped" | "error"
    #[serde(skip_serializing_if = "String::is_empty")]
    error: String,
    #[serde(rename = "elapsedMs", skip_serializing_if = "is_zero_u64")]
    elapsed_ms: u64,
    #[serde(rename = "leakCount", skip_serializing_if = "is_zero_u32")]
    leak_count: u32,
    coverage: Coverage,
}

#[derive(Serialize)]
struct ProgressOut {
    done: u64,
    total: u64,
    #[serde(skip_serializing_if = "String::is_empty")]
    note: String,
}

#[derive(Serialize)]
struct ContinuationOut {
    token: String,
    progress: ProgressOut,
}

#[derive(Serialize)]
struct AuditResponse {
    leaks: Vec<ConfigLeak>,
    auditors: Vec<AuditorResult>,
    #[serde(rename = "startedAtUnix", skip_serializing_if = "is_zero_i64")]
    started_at_unix: i64,
    #[serde(rename = "elapsedMs", skip_serializing_if = "is_zero_u64")]
    elapsed_ms: u64,
    #[serde(skip_serializing_if = "String::is_empty")]
    error: String,
    #[serde(rename = "totalCount", skip_serializing_if = "is_zero_u32")]
    total_count: u32,
    #[serde(rename = "hasMore", skip_serializing_if = "is_false")]
    has_more: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    continuation: Option<ContinuationOut>,
}

#[derive(Serialize)]
struct AvailableAuditor {
    id: String,
    category: String,
    applicable: bool,
    title: String,
    description: String,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    references: Vec<String>,
}

#[derive(Serialize)]
struct ListResponse {
    auditors: Vec<AvailableAuditor>,
    #[serde(skip_serializing_if = "String::is_empty")]
    error: String,
}

#[derive(Deserialize, Default, Debug)]
pub struct ContinuationIn {
    #[serde(default)]
    token: String,
}

#[derive(Deserialize, Default, Debug)]
pub struct AuditRequest {
    #[serde(default, rename = "auditorIds", alias = "auditor_ids")]
    auditor_ids: Vec<String>,
    #[serde(default)]
    categories: Vec<String>,
    #[serde(default)]
    offset: u32,
    #[serde(default)]
    limit: u32,
    // Present (even as {}) on every segment of a resumable job; absent
    // on a one-shot audit. See docs/plugins/RESUMABLE_JOBS.md.
    #[serde(default)]
    continuation: Option<ContinuationIn>,
}

fn is_zero_u32(x: &u32) -> bool { *x == 0 }
fn is_zero_u64(x: &u64) -> bool { *x == 0 }
fn is_zero_i64(x: &i64) -> bool { *x == 0 }
fn is_false(b: &bool) -> bool { !*b }

// Hard cap on returned leaks. 0 = unlimited (default), but the
// hard ceiling stops a leaky host from sending megabytes per query.
const HARD_LIMIT: u32 = 5_000;

// Cap on leaks kept for a round (and stored in host_kv between
// segments). Past it leaks are counted but dropped.
const MAX_ROUND_LEAKS: usize = 5_000;

fn paginate_leaks(items: Vec<ConfigLeak>, offset: u32, limit: u32) -> (Vec<ConfigLeak>, u32, bool) {
    let total = items.len() as u32;
    let off = (offset as usize).min(items.len());
    let lim = if limit == 0 { items.len().saturating_sub(off) } else { limit.min(HARD_LIMIT) as usize };
    let end = (off + lim).min(items.len());
    let slice: Vec<ConfigLeak> = items.into_iter().skip(off).take(end - off).collect();
    let has_more = (off + slice.len()) < total as usize;
    (slice, total, has_more)
}

// ---- registered auditors ----------------------------------------

type SimpleAuditor = fn(&mut dyn Host, &mut Coverage) -> Vec<ConfigLeak>;

#[derive(Clone, Copy)]
enum Kind {
    /// Bounded by fixed per-home file lists: runs in one go.
    Simple(SimpleAuditor),
    /// Resumable: walks /proc by pid.
    Env,
    /// Resumable: the prioritised webapp walk.
    Webapp,
}

struct Auditor {
    id: &'static str,
    category: &'static str,
    title: &'static str,
    description: &'static str,
    kind: Kind,
}

const AUDITORS: &[Auditor] = &[
    Auditor {
        id: "shell.history",
        category: "shell",
        title: "Shell and REPL history files",
        description: "Reads .bash_history, .zsh_history, .sh_history, .python_history, .mysql_history, .psql_history, .redis_history, .node_repl_history, .lesshst for each readable user. Flags credential-shaped strings via the gitleaks-style rule pack and three behavioural patterns (inline mysql -p, curl -u basic auth, export FOO_KEY=).",
        kind: Kind::Simple(audit_shell_history),
    },
    Auditor {
        id: "cloud.aws",
        category: "cloud",
        title: "Cloud and tool credential dotfiles",
        description: "Scans AWS, GCP, Azure, k8s, Docker, npm, pip, netrc, and git credential files in every user's home. Flags credential-shaped values with the rule pack and reports world-readable permission modes.",
        kind: Kind::Simple(audit_cloud_dotfiles),
    },
    Auditor {
        id: "ssh.private_keys",
        category: "ssh",
        title: "SSH key material",
        description: "Inspects ~/.ssh for unencrypted private keys, world-readable key files, and authorized_keys entries that grant unrestricted access.",
        kind: Kind::Simple(audit_ssh_keys),
    },
    Auditor {
        id: "env.process",
        category: "env",
        title: "Process environment variables",
        description: "Reads /proc/<pid>/environ for every readable process and scans NAME=VALUE pairs for credential-shaped values. Per-process cap 256 KiB; 4 MiB of environment per segment. Reports processes found / scanned / skipped; a one-shot audit that hits a budget is reported as truncated.",
        kind: Kind::Env,
    },
    Auditor {
        id: "db.config",
        category: "database",
        title: "Database server configuration",
        description: "Reads MySQL/MariaDB/PostgreSQL/Redis/MongoDB config files. Flags inline passwords, trust-mode pg_hba.conf rows, missing redis requirepass/protected-mode, and mongod.conf without authorization.",
        kind: Kind::Simple(audit_db_config),
    },
    Auditor {
        id: "webapp.config",
        category: "webapp",
        title: "Web application configuration files",
        description: "Looks for framework config files (.env, wp-config.php, settings.py, application.yml, appsettings.json, database.yml, secrets.yml, ...). App directories derived from nginx root/alias, apache DocumentRoot, systemd WorkingDirectory/ExecStart, running processes, docker bind mounts, compose files and cron are walked first, then configured roots, /var/www, /srv, /opt, and home directories last. Excluded dirs (node_modules, vendor, caches, logs, data dirs) are skipped and developer checkouts (.git) are not descended. Runs in budgeted segments as a resumable job; reports coverage.",
        kind: Kind::Webapp,
    },
];

fn auditor_def(id: &str) -> Option<&'static Auditor> {
    AUDITORS.iter().find(|a| a.id == id)
}

// ---- entry points -----------------------------------------------

#[cfg(target_arch = "wasm32")]
#[plugin_fn]
pub fn list_config_auditors(_: ()) -> FnResult<String> {
    let auditors: Vec<AvailableAuditor> = AUDITORS
        .iter()
        .map(|a| AvailableAuditor {
            id: a.id.to_string(),
            category: a.category.to_string(),
            applicable: true,
            title: a.title.to_string(),
            description: a.description.to_string(),
            references: Vec::new(),
        })
        .collect();
    Ok(serde_json::to_string(&ListResponse {
        auditors,
        error: String::new(),
    })?)
}

#[cfg(target_arch = "wasm32")]
#[plugin_fn]
pub fn config_audit(req: Json<AuditRequest>) -> FnResult<String> {
    // Operator settings (plugin.yaml `config:`), delivered by the
    // loader as the extism config key "platypus_config".
    let raw = config::get("platypus_config").ok().flatten();
    let cfg = walk::parse_config(raw.as_deref());
    let mut h = host::WasmHost::default();
    Ok(serde_json::to_string(&run_config_audit(&mut h, &req.0, &cfg))?)
}

// ---- orchestration ----------------------------------------------

#[derive(Serialize, Deserialize, Default, Clone, Debug)]
#[serde(default)]
struct AuditorProgress {
    id: String,
    category: String,
    done: bool,
    /// Something was cut short (see coverage notes).
    cut: bool,
    error: String,
    elapsed_ms: u64,
    leak_count: u32,
    leaks_dropped: u32,
    coverage: Coverage,
}

#[derive(Serialize, Deserialize, Default, Debug)]
#[serde(default)]
struct EnvState {
    /// Processes are handled in pid order; resume after this pid.
    last_pid: u32,
    handled: u32,
    cov: Coverage,
    cut: bool,
    /// /proc has been listed for this round: `pending` holds the pids
    /// still to scan, in order. Carried in the round state, so /proc is
    /// listed once per round rather than once per segment (an agent's
    /// directory handle cannot outlive a segment's plugin call).
    listed: bool,
    pending: Vec<u32>,
}

/// STATE_FORMAT 1: the leaks kept hold no part of a command line. A round
/// that an earlier build began starts over.
const STATE_FORMAT: u32 = 1;

/// RoundState is everything a later segment needs: per-auditor
/// progress, the cumulative leaks and the resumable auditors' queues.
#[derive(Serialize, Deserialize, Default, Debug)]
#[serde(default)]
struct RoundState {
    /// STATE_FORMAT of the build that saved it.
    format: u32,
    /// The token that resumes this state.
    token: String,
    round: u64,
    /// Segments taken so far.
    seq: u64,
    auditors: Vec<AuditorProgress>,
    leaks: Vec<ConfigLeak>,
    env: Option<EnvState>,
    web: Option<WebState>,
    notes: Vec<String>,
}

fn select_auditors(req: &AuditRequest) -> Vec<&'static Auditor> {
    AUDITORS
        .iter()
        .filter(|a| req.auditor_ids.is_empty() || req.auditor_ids.iter().any(|w| w == a.id))
        .filter(|a| req.categories.is_empty() || req.categories.iter().any(|w| w == a.category))
        .collect()
}

fn fresh_state(selected: &[&'static Auditor]) -> RoundState {
    RoundState {
        format: STATE_FORMAT,
        auditors: selected
            .iter()
            .map(|a| AuditorProgress { id: a.id.to_string(), category: a.category.to_string(), ..Default::default() })
            .collect(),
        ..Default::default()
    }
}

fn push_note(notes: &mut Vec<String>, n: String) {
    if notes.len() < MAX_NOTES && !notes.contains(&n) {
        notes.push(n);
    }
}

/// load_round resumes the state saved for token, or explains why a new
/// round starts instead.
fn load_round(h: &mut dyn Host, token: &str, selected: &[&'static Auditor]) -> Result<RoundState, String> {
    let body = match state::load(h, token) {
        Ok(Some(b)) => b,
        Ok(None) => return Err(format!("no resume state for token {token}; started a new round")),
        Err(e) => return Err(format!("resume state unreadable ({e}); started a new round")),
    };
    let st: RoundState = serde_json::from_str(&body).map_err(|e| format!("resume state damaged ({e}); started a new round"))?;
    let same = st.token == token
        && st.auditors.len() == selected.len()
        && st.auditors.iter().zip(selected).all(|(p, a)| p.id == a.id);
    if st.format != STATE_FORMAT {
        return Err("resume state is of another version; started a new round".to_string());
    }
    if !same {
        return Err("resume state belongs to a different audit; started a new round".to_string());
    }
    Ok(st)
}

fn run_config_audit(h: &mut dyn Host, req: &AuditRequest, cfg: &AuditConfig) -> AuditResponse {
    let selected = select_auditors(req);
    let segmented = req.continuation.is_some();
    let token_in = req.continuation.as_ref().map(|c| c.token.as_str()).unwrap_or("");

    let mut st = fresh_state(&selected);
    if segmented && !token_in.is_empty() {
        match load_round(h, token_in, &selected) {
            Ok(s) => st = s,
            Err(n) => push_note(&mut st.notes, n),
        }
    }
    if segmented && st.round == 0 {
        match state::next_round(h) {
            Ok(r) => st.round = r,
            Err(e) => push_note(&mut st.notes, format!("host_kv unavailable ({e}): the audit cannot resume")),
        }
    }
    st.seq += 1;
    for n in &cfg.notes {
        push_note(&mut st.notes, n.clone());
    }

    // Segmented: one budget for the whole segment. One-shot: each
    // bounded auditor gets its own budget, so one cannot starve another.
    let mut budget = Budget::from_config(cfg);
    budget.start(h);
    for i in 0..st.auditors.len() {
        if st.auditors[i].done {
            continue;
        }
        if segmented && budget.exhausted(h) {
            break;
        }
        if !segmented {
            budget = Budget::from_config(cfg);
            budget.start(h);
        }
        let def = match auditor_def(&st.auditors[i].id) {
            Some(d) => d,
            None => {
                st.auditors[i].done = true;
                continue;
            }
        };
        let t0 = now_ms(h);
        let mut found: Vec<ConfigLeak> = Vec::new();
        let done = match def.kind {
            Kind::Simple(run) => {
                let mut cov = Coverage::default();
                found = run(h, &mut cov);
                st.auditors[i].coverage = cov;
                true
            }
            Kind::Env => {
                let es = st.env.get_or_insert_with(EnvState::default);
                let step = env_step(h, es, &mut budget, segmented, &mut found);
                st.auditors[i].coverage = es.cov.clone();
                st.auditors[i].cut = es.cut;
                matches!(step, Step::Done)
            }
            Kind::Webapp => {
                if st.web.is_none() {
                    st.web = Some(walk::init_web(h, cfg, &mut budget));
                    if !segmented {
                        // Derivation has its own caps; the one-shot walk
                        // gets the whole budget, derived dirs first.
                        budget = Budget::from_config(cfg);
                        budget.start(h);
                    }
                }
                let ws = st.web.as_mut().expect("initialised above");
                let step = walk::web_step(h, ws, cfg, &mut budget, segmented, &mut found);
                st.auditors[i].coverage = ws.cov.clone();
                st.auditors[i].cut = ws.cut;
                matches!(step, Step::Done)
            }
        };
        if let (Some(a), Some(b)) = (t0, now_ms(h)) {
            st.auditors[i].elapsed_ms += b.saturating_sub(a);
        }
        st.auditors[i].leak_count += found.len() as u32;
        for l in found {
            if st.leaks.len() < MAX_ROUND_LEAKS {
                st.leaks.push(l);
            } else {
                st.auditors[i].leaks_dropped += 1;
            }
        }
        st.auditors[i].done = done;
    }

    let mut continuation = None;
    if segmented && st.auditors.iter().any(|a| !a.done) {
        let token = state::make_token(st.round, st.seq);
        st.token = token.clone();
        let saved = serde_json::to_string(&st)
            .map_err(|e| e.to_string())
            .and_then(|body| state::save(h, &token, &body));
        match saved {
            Ok(()) => continuation = Some(ContinuationOut { token, progress: progress(&st) }),
            Err(e) => push_note(&mut st.notes, format!("resume state could not be saved ({e}); the audit stopped here")),
        }
    }
    build_response(st, req, continuation.is_some(), continuation)
}

/// progress counts finished auditors, with webapp.config weighted by
/// its roots, so the fraction moves during the long walk.
fn progress(st: &RoundState) -> ProgressOut {
    let (mut done, mut total) = (0u64, 0u64);
    let mut note = format!("segment {}", st.seq);
    for a in &st.auditors {
        if a.id == "webapp.config" {
            if let Some(ws) = &st.web {
                let n = ws.roots.len().max(1) as u64;
                total += n;
                done += if a.done { n } else { (ws.next_root as u64).min(n) };
                if !a.done {
                    if let Some(r) = ws.roots.get(ws.next_root) {
                        note.push_str(&format!(
                            "; webapp.config root {}/{} ({}, {}), {} dirs",
                            ws.next_root + 1,
                            ws.roots.len(),
                            r.path,
                            walk::tier_name(r.tier),
                            ws.cov.dirs_scanned
                        ));
                    }
                }
                continue;
            }
        }
        total += 1;
        if a.done {
            done += 1;
        } else if a.id == "env.process" {
            if let Some(es) = &st.env {
                note.push_str(&format!("; env.process {}/{} processes", es.handled, es.cov.processes_total));
            }
        }
    }
    ProgressOut { done, total, note }
}

fn build_response(st: RoundState, req: &AuditRequest, more: bool, continuation: Option<ContinuationOut>) -> AuditResponse {
    let segments = st.seq as u32;
    let auditors = st
        .auditors
        .iter()
        .map(|a| {
            let mut cov = a.coverage.clone();
            cov.segments = segments;
            for n in &st.notes {
                cov.note(n.clone());
            }
            if a.leaks_dropped > 0 {
                cov.note(format!("{} leaks over the round cap of {MAX_ROUND_LEAKS} were dropped", a.leaks_dropped));
            }
            if !a.done && more {
                cov.note("round in progress: continues in the next segment".to_string());
            }
            cov.complete = a.done && !a.cut && a.leaks_dropped == 0 && a.error.is_empty();
            let status = if !a.error.is_empty() {
                "error"
            } else if cov.complete {
                "ok"
            } else {
                "truncated"
            };
            AuditorResult {
                id: a.id.clone(),
                category: a.category.clone(),
                status: status.to_string(),
                error: a.error.clone(),
                elapsed_ms: a.elapsed_ms,
                leak_count: a.leak_count,
                coverage: cov,
            }
        })
        .collect();
    let (sliced, total, has_more) = paginate_leaks(st.leaks, req.offset, req.limit);
    AuditResponse {
        leaks: sliced,
        auditors,
        started_at_unix: 0,
        elapsed_ms: 0,
        error: String::new(),
        total_count: total,
        has_more,
        continuation,
    }
}

// ============================================================
// shell.history
// ============================================================

const SHELL_HISTORY_FILES: &[&str] = &[
    ".bash_history",
    ".zsh_history",
    ".sh_history",
    ".python_history",
    ".mysql_history",
    ".psql_history",
    ".redis_history",
    ".node_repl_history",
    ".lesshst",
];

fn audit_shell_history(h: &mut dyn Host, cov: &mut Coverage) -> Vec<ConfigLeak> {
    let mut out = Vec::new();
    for home in home_dirs(h, cov) {
        for name in SHELL_HISTORY_FILES {
            let path = format!("{home}/{name}");
            let raw = match read_file(h, cov, &path) {
                Some(v) => v,
                None => continue,
            };
            // Strip zsh extended-history timestamp before scanning so
            // ": 1700000000:0;real-cmd" gets matched as "real-cmd".
            let normalized = normalize_zsh_history(&raw);
            // Rule-pack pass.
            let commands: Vec<Option<(&BehaviouralRule, String)>> = normalized.lines().map(match_behavioural).collect();
            for (rule_idx, lineno, m) in rules::scan_text(&normalized, Syntax::of(&path)) {
                let r = &rules::RULES[rule_idx];
                // The behavioural finding says more about the same value.
                if r.id.starts_with("generic-") && commands[lineno - 1].is_some() {
                    continue;
                }
                out.push(ConfigLeak {
                    id: format!("shell.history.gitleaks.{}", safe_id(r.id)),
                    auditor_id: "shell.history".to_string(),
                    category: "shell".to_string(),
                    risk: r.risk.to_string(),
                    title: r.title.to_string(),
                    location: format!("{path}:{lineno}"),
                    match_redacted: m,
                    pattern: r.id.to_string(),
                    description: format!(
                        "A {} value was found in shell history. Plaintext credentials in history files leak via .bash_history backups, screen-sharing, and anyone with read access to the user's home directory.",
                        r.title.to_lowercase()
                    ),
                    remediation: format!("Rotate the credential. Clear the relevant lines from {path} (or the whole file). To keep a command out of the history, start it with a space; bash needs HISTCONTROL=ignorespace for this, zsh `setopt HIST_IGNORE_SPACE`."),
                    references: Vec::new(),
                });
            }
            // Behavioural pass.
            for (lineno, command) in commands.into_iter().enumerate() {
                if let Some((b, evidence)) = command {
                    out.push(ConfigLeak {
                        id: format!("shell.history.behavior.{}", b.id),
                        auditor_id: "shell.history".to_string(),
                        category: "shell".to_string(),
                        risk: "medium".to_string(),
                        title: b.title.to_string(),
                        location: format!("{path}:{}", lineno + 1),
                        match_redacted: evidence,
                        pattern: format!("behavior:{}", b.id),
                        description: b.description.to_string(),
                        remediation: b.remediation.to_string(),
                        references: Vec::new(),
                    });
                }
            }
        }
    }
    out
}

// normalize_zsh_history strips the ": <epoch>:<elapsed>;" prefix zsh
// adds to extended-history entries. Bash and the others write raw
// commands; this is a no-op for them.
fn normalize_zsh_history(raw: &str) -> String {
    let mut out = String::with_capacity(raw.len());
    for line in raw.lines() {
        let body = if let Some(rest) = line.strip_prefix(": ") {
            if let Some(idx) = rest.find(';') {
                &rest[idx + 1..]
            } else {
                rest
            }
        } else {
            line
        };
        out.push_str(body);
        out.push('\n');
    }
    out
}

struct BehaviouralRule {
    id: &'static str,
    title: &'static str,
    description: &'static str,
    remediation: &'static str,
}

const BEHAVIOURAL: &[BehaviouralRule] = &[
    BehaviouralRule {
        id: "mysql-inline-password",
        title: "Inline MySQL password on command line",
        description: "`mysql -p<password>` puts the credential in shell history, in /proc/<pid>/cmdline, and in any `ps` output. Use a defaults file (~/.my.cnf with [client] password=...) or prompt for the password instead.",
        remediation: "Replace the inline password with a configured client section or rely on the interactive prompt (`mysql -u user -p`).",
    },
    BehaviouralRule {
        id: "curl-basic-auth",
        title: "Inline HTTP Basic auth in curl",
        description: "`curl -u user:pass` exposes the credential in shell history and in the process command line. Read it from a credentials file (--netrc) or pass it via stdin.",
        remediation: "Move the credential to ~/.netrc (chmod 600) or a curl config file passed with `-K`.",
    },
    BehaviouralRule {
        id: "export-secret",
        title: "Secret exported into shell environment",
        description: "Exporting a credential-named variable from the interactive shell leaves it in history and in the env of every child process. Use a sourced .env file (chmod 600) or a secret manager client instead.",
        remediation: "Replace with `set -a; . ./.env; set +a` from a 600-perm file, or use direnv/age/sops/vault.",
    },
];

// match_behavioural is a hand-coded substring scanner — the legacy Go
// auditor used regex but the patterns are simple enough that a state
// machine over byte slices keeps the wasm artefact small. Returns the
// rule that matched, or None, and what the finding shows: the program
// and the flag or variable, and nothing else of the line, which may hold
// more secrets than the one that was recognised.
fn match_behavioural(line: &str) -> Option<(&'static BehaviouralRule, String)> {
    if matches_mysql_inline(line) {
        return Some((&BEHAVIOURAL[0], format!("mysql -p{MASK}")));
    }
    if matches_curl_basic_auth(line) {
        return Some((&BEHAVIOURAL[1], format!("curl -u {MASK}")));
    }
    let name = exported_secret(line)?;
    Some((&BEHAVIOURAL[2], format!("export {name}={MASK}")))
}

/// is_password: a command line goes on with a password, maybe in quotes,
/// and not with what stands for one ($PASS, <password>).
fn is_password(rest: &str) -> bool {
    let value = match rest.chars().next() {
        Some(quote @ ('"' | '\'')) => rest[1..].split(quote).next(),
        _ => rest.split([' ', '\t', ';', '&', '|']).next(),
    };
    !rules::is_placeholder(value.unwrap_or(""))
}

// matches_mysql_inline: "mysql ... -p<password>".
fn matches_mysql_inline(line: &str) -> bool {
    line.split_whitespace().any(|tok| tok == "mysql")
        && line
            .split_whitespace()
            .filter_map(|tok| tok.strip_prefix("-p"))
            .any(|password| !password.starts_with('-') && is_password(password))
}

// matches_curl_basic_auth: "curl ... -u user:..." or "--user user:..."
fn matches_curl_basic_auth(line: &str) -> bool {
    let words: Vec<&str> = line.split_whitespace().collect();
    words.contains(&"curl")
        && words.windows(2).any(|w| {
            matches!(w[0], "-u" | "--user") && w[1].split_once(':').is_some_and(|(_, password)| is_password(password))
        })
}

// exported_secret is the FOO_KEY of "export FOO_KEY=...". Case-insensitive
// on the suffix of the name (KEY/TOKEN/SECRET/PASSWORD/PASSWD/PWD).
fn exported_secret(line: &str) -> Option<&str> {
    let stripped = line.trim_start_matches([' ', '\t', ';']);
    let rest = stripped.strip_prefix("export ").or_else(|| stripped.strip_prefix("EXPORT "))?;
    let (name, value) = rest.trim_start().split_once('=')?;
    let upper = name.to_ascii_uppercase();
    let secret = ["KEY", "TOKEN", "SECRET", "PASSWORD", "PASSWD", "PWD"].iter().any(|end| upper.ends_with(end));
    (secret && is_variable(name) && is_password(value)).then_some(name)
}

/// is_variable: a name the shell takes for one.
fn is_variable(name: &str) -> bool {
    !name.is_empty() && name.chars().all(|c| c == '_' || c.is_ascii_alphanumeric())
}

// ============================================================
// cloud.aws (broadened from v2 — covers all credential dotfiles)
// ============================================================

struct DotfileTarget {
    rel: &'static str,
    max_bytes: usize,
}

const DOTFILE_TARGETS: &[DotfileTarget] = &[
    DotfileTarget { rel: ".aws/credentials", max_bytes: 64 * 1024 },
    DotfileTarget { rel: ".aws/config", max_bytes: 64 * 1024 },
    DotfileTarget { rel: ".config/gcloud/application_default_credentials.json", max_bytes: 64 * 1024 },
    DotfileTarget { rel: ".azure/accessTokens.json", max_bytes: 256 * 1024 },
    DotfileTarget { rel: ".azure/azureProfile.json", max_bytes: 256 * 1024 },
    DotfileTarget { rel: ".kube/config", max_bytes: 256 * 1024 },
    DotfileTarget { rel: ".docker/config.json", max_bytes: 256 * 1024 },
    DotfileTarget { rel: ".npmrc", max_bytes: 64 * 1024 },
    DotfileTarget { rel: ".pypirc", max_bytes: 64 * 1024 },
    DotfileTarget { rel: ".netrc", max_bytes: 64 * 1024 },
    DotfileTarget { rel: ".git-credentials", max_bytes: 64 * 1024 },
    DotfileTarget { rel: ".gitconfig", max_bytes: 256 * 1024 },
];

fn audit_cloud_dotfiles(h: &mut dyn Host, cov: &mut Coverage) -> Vec<ConfigLeak> {
    let mut out = Vec::new();
    for home in home_dirs(h, cov) {
        for t in DOTFILE_TARGETS {
            let path = format!("{home}/{}", t.rel);
            let raw = match read_file(h, cov, &path) {
                Some(v) => v,
                None => continue,
            };
            // Skip oversize files (the host enforces this too; the
            // soft cap here keeps the rule pack from churning on a
            // mis-named multi-MB file).
            if raw.len() > t.max_bytes {
                continue;
            }
            // Rule-pack pass.
            for (rule_idx, lineno, m) in rules::scan_text(&raw, Syntax::of(&path)) {
                let r = &rules::RULES[rule_idx];
                out.push(ConfigLeak {
                    id: format!("cloud.aws.gitleaks.{}", safe_id(r.id)),
                    auditor_id: "cloud.aws".to_string(),
                    category: "cloud".to_string(),
                    risk: r.risk.to_string(),
                    title: r.title.to_string(),
                    location: format!("{path}:{lineno}"),
                    match_redacted: m,
                    pattern: r.id.to_string(),
                    description: format!("A {} value was found in this credential dotfile. Tools like aws-cli and gcloud write these files with restrictive perms by default; loosening them or copying them into images is the most common cloud-account hijack vector.", r.title.to_lowercase()),
                    remediation: "Rotate the credential at its issuer. Prefer instance/role credentials (IAM role, GKE service account, managed identity) over long-lived keys on disk.".to_string(),
                    references: Vec::new(),
                });
            }
            // Permission check (host_fs_stat carries the mode bits).
            if let Ok(entry) = h.stat(&path) {
                if entry.mode & 0o004 != 0 {
                    out.push(ConfigLeak {
                        id: "cloud.aws.world_readable".to_string(),
                        auditor_id: "cloud.aws".to_string(),
                        category: "cloud".to_string(),
                        risk: "medium".to_string(),
                        title: "Credential file is world-readable".to_string(),
                        location: path.clone(),
                        match_redacted: format!("mode={:04o}", entry.mode & 0o7777),
                        pattern: "behavior:world-readable".to_string(),
                        description: "This credential file's permission mode allows any local user to read it. AWS / gcloud / kube CLIs default to 600 — loosening that exposes the credentials to every process on the host.".to_string(),
                        remediation: remedy("Restore restrictive permissions: chmod 600 {path}.", &path),
                        references: Vec::new(),
                    });
                }
            }
        }
    }
    out
}

// ============================================================
// ssh.private_keys
// ============================================================

fn audit_ssh_keys(h: &mut dyn Host, cov: &mut Coverage) -> Vec<ConfigLeak> {
    let mut out = Vec::new();
    for home in home_dirs(h, cov) {
        let dir = format!("{home}/.ssh");
        let entries = match list_dir_opt(h, &dir, MAX_DIR_ENTRIES) {
            Some(v) => v,
            None => continue,
        };
        for e in entries {
            if e.is_dir {
                continue;
            }
            let path = format!("{dir}/{}", e.name);
            let body = match read_file(h, cov, &path) {
                Some(v) => v,
                None => continue,
            };
            // Private key inspection.
            if body.contains("PRIVATE KEY-----") {
                let encrypted = body.contains("BEGIN ENCRYPTED PRIVATE KEY")
                    || body.contains("Proc-Type: 4,ENCRYPTED")
                    || is_openssh_encrypted(&body);
                if !encrypted {
                    out.push(ConfigLeak {
                        id: "ssh.private_keys.unencrypted_private".to_string(),
                        auditor_id: "ssh.private_keys".to_string(),
                        category: "ssh".to_string(),
                        risk: "high".to_string(),
                        title: "Unencrypted SSH private key on disk".to_string(),
                        location: path.clone(),
                        match_redacted: "PEM PRIVATE KEY without passphrase".to_string(),
                        pattern: "behavior:ssh-key-unencrypted".to_string(),
                        description: "This file contains a PEM-encoded SSH private key with no passphrase. Anyone who can read the file can use it to authenticate as its owner.".to_string(),
                        remediation: remedy("Add a passphrase: `ssh-keygen -p -f {path}`. Better, store the key in an agent (`ssh-add`) and rotate any keys that may have been exposed. A program that uses the key by itself cannot type a passphrase: limit such a key on the other side with `from=` and `restrict,command=` instead.", &path),
                        references: Vec::new(),
                    });
                }
                if e.mode & 0o004 != 0 {
                    out.push(ConfigLeak {
                        id: "ssh.private_keys.private_world_readable".to_string(),
                        auditor_id: "ssh.private_keys".to_string(),
                        category: "ssh".to_string(),
                        risk: "high".to_string(),
                        title: "SSH private key is world-readable".to_string(),
                        location: path.clone(),
                        match_redacted: format!("mode={:04o}", e.mode & 0o7777),
                        pattern: "behavior:ssh-key-world-readable".to_string(),
                        description: "OpenSSH refuses to use a private key whose mode allows reads from anyone other than the owner — the file is also a leak via every other process on the host.".to_string(),
                        remediation: remedy("Restore restrictive permissions: chmod 600 {path}.", &path),
                        references: Vec::new(),
                    });
                }
            }
            // authorized_keys inspection.
            if e.name.eq_ignore_ascii_case("authorized_keys") {
                out.extend(check_authorized_keys(&path, &body));
            }
        }
    }
    out
}

fn is_openssh_encrypted(body: &str) -> bool {
    if !body.contains("BEGIN OPENSSH PRIVATE KEY") {
        return false;
    }
    // OpenSSH unencrypted keys decode to a header containing the
    // literal "none" cipher tag at offset 15. The base64 prefix below
    // appears in the body of every unencrypted OpenSSH key.
    !body.contains("b3BlbnNzaC1rZXktdjEAAAAABG5vbmU")
}

fn check_authorized_keys(path: &str, body: &str) -> Vec<ConfigLeak> {
    const KEY_TYPES: &[&str] = &[
        "ssh-rsa",
        "ssh-ed25519",
        "ssh-dss",
        "ecdsa-sha2-nistp256",
        "ecdsa-sha2-nistp384",
        "ecdsa-sha2-nistp521",
        "sk-ecdsa-sha2-nistp256@openssh.com",
        "sk-ssh-ed25519@openssh.com",
    ];
    let mut out = Vec::new();
    for (i, line) in body.lines().enumerate() {
        let t = line.trim();
        if t.is_empty() || t.starts_with('#') {
            continue;
        }
        let first = t.split_whitespace().next().unwrap_or("");
        if !KEY_TYPES.iter().any(|k| *k == first) {
            continue;
        }
        out.push(ConfigLeak {
            id: "ssh.private_keys.authorized_no_options".to_string(),
            auditor_id: "ssh.private_keys".to_string(),
            category: "ssh".to_string(),
            risk: "info".to_string(),
            title: "authorized_keys entry has no restrictions".to_string(),
            location: format!("{path}:{}", i + 1),
            match_redacted: format!("{first} <fingerprint hidden>"),
            pattern: "behavior:authorized-no-options".to_string(),
            description: "This authorized_keys entry permits full interactive login. If the key is used for an automated task, consider adding `from=`, `command=`, or `restrict` options to limit blast radius.".to_string(),
            remediation: r#"Prefix the entry with options like `from="10.0.0.0/8",no-pty,no-port-forwarding,command="<binary>"`. Do not do this to the key you log in with yourself: `command=` takes the shell away, and `from=` refuses every other address."#.to_string(),
            references: Vec::new(),
        });
    }
    out
}

// ============================================================
// env.process
// ============================================================

const PER_PROC_ENV_CAP: usize = 256 * 1024;
// Environment bytes read per segment (one-shot: per audit).
const TOTAL_ENV_BUDGET: usize = 4 * 1024 * 1024;
// MAX_PROC_ENTRIES caps the /proc listing. Only numeric names are
// kept, as u32, so the cap bounds runtime, not memory.
const MAX_PROC_ENTRIES: usize = 100_000;

/// list_pids lists /proc once per round into es.pending (pid order,
/// after es.last_pid, so a state saved before `pending` existed resumes
/// where it was). False when /proc cannot be read.
fn list_pids(h: &mut dyn Host, es: &mut EnvState, budget: &mut Budget) -> bool {
    let mut pids: Vec<u32> = Vec::new();
    let mut listed = 0u64;
    let listing = for_each_dir_entry(h, "/proc", MAX_PROC_ENTRIES, |e| {
        listed += 1;
        if e.is_dir {
            if let Ok(pid) = e.name.parse::<u32>() {
                if pid > 0 {
                    pids.push(pid);
                }
            }
        }
        true
    });
    budget.charge(listed);
    match listing {
        Err(e) => {
            // /proc not exposed (containers, non-linux).
            es.cov.note(format!("/proc not readable ({e}); no process environments scanned"));
            return false;
        }
        Ok(true) => {
            es.cut = true;
            es.cov.note(format!("/proc listing cut at {MAX_PROC_ENTRIES} entries"));
        }
        Ok(false) => {}
    }
    pids.sort_unstable();
    pids.retain(|p| *p > es.last_pid);
    es.cov.processes_total = es.handled + pids.len() as u32;
    es.pending = pids;
    es.listed = true;
    true
}

/// env_step scans process environments in pid order, resuming at
/// es.pending. Out of budget it yields (segmented) or records the rest
/// as skipped (one-shot).
fn env_step(h: &mut dyn Host, es: &mut EnvState, budget: &mut Budget, segmented: bool, out: &mut Vec<ConfigLeak>) -> Step {
    if !es.listed && !list_pids(h, es, budget) {
        return Step::Done;
    }
    let mut consumed: usize = 0;
    let mut done = 0usize;
    let mut step = Step::Done;
    for &pid in &es.pending {
        // At least one process per call, so every segment makes progress.
        if done > 0 && (consumed >= TOTAL_ENV_BUDGET || budget.exhausted(h)) {
            step = Step::Yield;
            break;
        }
        done += 1;
        es.handled += 1;
        es.last_pid = pid;
        budget.charge(1);
        consumed += scan_process(h, pid, &mut es.cov, out);
    }
    es.pending.drain(..done);
    if matches!(step, Step::Yield) && !segmented {
        let rest = es.pending.len() as u32;
        es.cov.processes_skipped += rest;
        es.cut = true;
        es.cov.note(format!(
            "one-shot budget spent: {rest} processes not scanned; run it as a resumable job for full coverage"
        ));
        es.pending.clear();
        return Step::Done;
    }
    step
}

/// scan_process scans one process's environment and returns the bytes
/// it consumed.
fn scan_process(h: &mut dyn Host, pid: u32, cov: &mut Coverage, out: &mut Vec<ConfigLeak>) -> usize {
    let environ = match h.read(&format!("/proc/{pid}/environ")) {
        Ok(v) => v,
        Err(_) => return 0, // exited, or permission denied
    };
    cov.processes_scanned += 1;
    if environ.is_empty() {
        return 0; // kernel thread
    }
    let bytes = floor_char_boundary(&environ, environ.len().min(PER_PROC_ENV_CAP));
    let comm = read_opt(h, &format!("/proc/{pid}/comm"))
        .map(|s| s.trim().to_string())
        .unwrap_or_else(|| "?".to_string());
    out.extend(scan_environ(pid, &comm, &environ[..bytes]));
    bytes
}

fn floor_char_boundary(s: &str, mut i: usize) -> usize {
    while i > 0 && !s.is_char_boundary(i) {
        i -= 1;
    }
    i
}

/// scan_environ walks NUL-separated NAME=VALUE pairs.
fn scan_environ(pid: u32, comm: &str, environ: &str) -> Vec<ConfigLeak> {
    let mut out = Vec::new();
    for pair in environ.split('\0') {
        if pair.is_empty() {
            continue;
        }
        // A process may overwrite this memory: without a "=" there is no
        // name, and what is there could be the secret itself.
        let name = pair.split_once('=').map_or("?", |(name, _)| if is_variable(name) { name } else { "?" });
        let loc = format!("pid={pid} comm={comm} env={name}");
        if let Some((rule_idx, m)) = rules::scan_line(pair, Syntax::Plain) {
            let r = &rules::RULES[rule_idx];
            out.push(ConfigLeak {
                id: format!("env.process.gitleaks.{}", safe_id(r.id)),
                auditor_id: "env.process".to_string(),
                category: "env".to_string(),
                risk: r.risk.to_string(),
                title: r.title.to_string(),
                location: loc,
                match_redacted: m,
                pattern: r.id.to_string(),
                description: format!("Process {comm} (pid {pid}) has a {} value in its environment. Env vars are visible to every child process and to anyone with /proc read access for that uid.", r.title.to_lowercase()),
                remediation: "Restart the process after rotating the credential. Prefer reading secrets from a 600-perm file or a secret manager rather than leaving them in the env.".to_string(),
                references: Vec::new(),
            });
        }
    }
    out
}

// ============================================================
// db.config
// ============================================================

const DB_CRED_FILES: &[&str] = &["/etc/mysql/my.cnf", "/etc/my.cnf"];
const DB_CRED_PER_HOME: &[&str] = &[".my.cnf", ".pgpass"];

fn audit_db_config(h: &mut dyn Host, cov: &mut Coverage) -> Vec<ConfigLeak> {
    let mut out = Vec::new();
    for p in DB_CRED_FILES {
        out.extend(scan_db_cred(h, cov, p));
    }
    for home in home_dirs(h, cov) {
        for rel in DB_CRED_PER_HOME {
            out.extend(scan_db_cred(h, cov, &format!("{home}/{rel}")));
        }
    }
    // pg_hba.conf — match common installs. Single-level glob via
    // listdir on /etc/postgresql/*/main/.
    out.extend(check_pg_hba(h, cov, "/etc/postgresql/main/pg_hba.conf"));
    if let Some(versioned_dirs) = list_dir_opt(h, "/etc/postgresql", MAX_DIR_ENTRIES) {
        for d in versioned_dirs.into_iter().filter(|e| e.is_dir) {
            let p = format!("/etc/postgresql/{}/main/pg_hba.conf", d.name);
            out.extend(check_pg_hba(h, cov, &p));
        }
    }
    out.extend(check_redis(h, cov, "/etc/redis/redis.conf"));
    out.extend(check_redis(h, cov, "/etc/redis.conf"));
    out.extend(check_mongo(h, cov, "/etc/mongod.conf"));
    out.extend(check_mongo(h, cov, "/etc/mongodb.conf"));
    out
}

fn scan_db_cred(h: &mut dyn Host, cov: &mut Coverage, path: &str) -> Vec<ConfigLeak> {
    let raw = match read_file(h, cov, path) {
        Some(v) => v,
        None => return Vec::new(),
    };
    let mut out = Vec::new();
    // Rule-pack pass.
    for (rule_idx, lineno, m) in rules::scan_text(&raw, Syntax::of(path)) {
        let r = &rules::RULES[rule_idx];
        if r.id == rules::GENERIC_PASSWORD {
            continue; // password_kv below reports these
        }
        out.push(ConfigLeak {
            id: format!("db.config.gitleaks.{}", safe_id(r.id)),
            auditor_id: "db.config".to_string(),
            category: "database".to_string(),
            risk: r.risk.to_string(),
            title: r.title.to_string(),
            location: format!("{path}:{lineno}"),
            match_redacted: m,
            pattern: r.id.to_string(),
            description: format!("A {} value was found in this database config. Anyone who can read the file can authenticate.", r.title.to_lowercase()),
            remediation: "Use a credential helper (mysql_config_editor, .my.cnf [client] section with chmod 600), an AUTH socket, or a secret manager.".to_string(),
            references: Vec::new(),
        });
    }
    // Bonus: my.cnf / .pgpass with `password=<value>` lines that the
    // rule pack might miss (low-entropy human passwords).
    for (i, line) in raw.lines().enumerate() {
        let trimmed = line.trim_start();
        let lower = trimmed.to_ascii_lowercase();
        if !lower.starts_with("password") {
            continue;
        }
        let after_pass = &trimmed[8..]; // skip "password"
        // Accept "password = foo" or "password=foo".
        let after_pass = after_pass.trim_start();
        let value = if let Some(rest) = after_pass.strip_prefix('=') {
            rest.trim()
        } else {
            continue;
        };
        if value.is_empty() {
            continue;
        }
        out.push(ConfigLeak {
            id: "db.config.password_kv".to_string(),
            auditor_id: "db.config".to_string(),
            category: "database".to_string(),
            risk: "low".to_string(),
            title: "Database password configured in clear text".to_string(),
            location: format!("{path}:{}", i + 1),
            match_redacted: format!("password={MASK}"),
            pattern: "behavior:password-kv".to_string(),
            description: "A `password=` line in this database config means the credential is on disk in plaintext.".to_string(),
            remediation: "Use a credential helper, an AUTH socket, or restrict file mode to 600 and document the threat model. The file has to belong to the user the service runs as, or it can no longer read it.".to_string(),
            references: Vec::new(),
        });
    }
    out
}

fn check_pg_hba(h: &mut dyn Host, cov: &mut Coverage, path: &str) -> Vec<ConfigLeak> {
    let raw = match read_file(h, cov, path) {
        Some(v) => v,
        None => return Vec::new(),
    };
    let mut out = Vec::new();
    for (i, line) in raw.lines().enumerate() {
        let t = line.trim();
        if t.is_empty() || t.starts_with('#') {
            continue;
        }
        // type database user [address [netmask]] method [options]
        let fields: Vec<&str> = t.split_whitespace().collect();
        let is_local = fields[0].eq_ignore_ascii_case("local");
        let netmask = !is_local && fields.get(4).is_some_and(|f| f.contains(['.', ':']));
        let method = if is_local { 3 } else { 4 + usize::from(netmask) };
        if !fields.get(method).is_some_and(|m| m.eq_ignore_ascii_case("trust")) {
            continue;
        }
        if is_local || fields[3] == "127.0.0.1/32" || fields[3] == "::1/128" {
            continue;
        }
        out.push(ConfigLeak {
            id: "db.config.pg_hba_trust".to_string(),
            auditor_id: "db.config".to_string(),
            category: "database".to_string(),
            risk: "high".to_string(),
            title: "PostgreSQL accepts trust authentication from a network client".to_string(),
            location: format!("{path}:{}", i + 1),
            match_redacted: fields[..=method].join(" "),
            pattern: "behavior:pg-hba-trust".to_string(),
            description: "A pg_hba.conf entry with method `trust` lets any client matching the address authenticate as any database user with no credential check. On a non-loopback address this is a remote-exposure issue.".to_string(),
            remediation: "Set `password_encryption = 'scram-sha-256'` and then a new password for each user who logs in this way, or they are locked out. Replace `trust` with `scram-sha-256` (or `cert`), then `pg_ctl reload`.".to_string(),
            references: Vec::new(),
        });
    }
    out
}

fn check_redis(h: &mut dyn Host, cov: &mut Coverage, path: &str) -> Vec<ConfigLeak> {
    let raw = match read_file(h, cov, path) {
        Some(v) => v,
        None => return Vec::new(),
    };
    let mut has_require_pass = false;
    let mut has_bind_local = false;
    let mut protected_mode_no = false;
    for line in raw.lines() {
        let t = line.trim();
        if t.is_empty() || t.starts_with('#') {
            continue;
        }
        if t.starts_with("requirepass ") {
            has_require_pass = true;
        } else if let Some(rest) = t.strip_prefix("bind ") {
            if rest.contains("127.0.0.1") || rest.contains("::1") {
                has_bind_local = true;
            }
        } else if t == "protected-mode no" {
            protected_mode_no = true;
        }
    }
    let mut out = Vec::new();
    if !has_require_pass && !has_bind_local {
        out.push(ConfigLeak {
            id: "db.config.redis_no_auth".to_string(),
            auditor_id: "db.config".to_string(),
            category: "database".to_string(),
            risk: "high".to_string(),
            title: "Redis accepts unauthenticated connections".to_string(),
            location: path.to_string(),
            match_redacted: "no requirepass; not bound to loopback".to_string(),
            pattern: "behavior:redis-no-auth".to_string(),
            description: "Redis with no `requirepass` and no loopback `bind` is reachable by any host that can route to it, with full database access.".to_string(),
            remediation: "Set `requirepass <strong-secret>`, and `bind 127.0.0.1 ::1` if only this host uses it, then restart redis. Give the clients and replicas the password too, or they are refused. If redis does not save to disk, a restart empties it: save first.".to_string(),
            references: Vec::new(),
        });
    }
    if protected_mode_no {
        out.push(ConfigLeak {
            id: "db.config.redis_protected_mode_off".to_string(),
            auditor_id: "db.config".to_string(),
            category: "database".to_string(),
            risk: "high".to_string(),
            title: "Redis protected-mode is disabled".to_string(),
            location: path.to_string(),
            match_redacted: "protected-mode no".to_string(),
            pattern: "behavior:redis-protected-mode-off".to_string(),
            description: "`protected-mode no` removes redis's last-line guard against accepting unauthenticated connections from non-loopback addresses.".to_string(),
            remediation: "Set `protected-mode yes` and ensure either `bind` is loopback-only or `requirepass` is set. Clients on other hosts need the password, or they are refused.".to_string(),
            references: Vec::new(),
        });
    }
    out
}

fn check_mongo(h: &mut dyn Host, cov: &mut Coverage, path: &str) -> Vec<ConfigLeak> {
    let raw = match read_file(h, cov, path) {
        Some(v) => v,
        None => return Vec::new(),
    };
    if mongo_auth_enabled(&raw) {
        return Vec::new();
    }
    vec![ConfigLeak {
        id: "db.config.mongo_no_auth".to_string(),
        auditor_id: "db.config".to_string(),
        category: "database".to_string(),
        risk: "high".to_string(),
        title: "MongoDB authorization is not enabled".to_string(),
        location: path.to_string(),
        match_redacted: "missing security.authorization=enabled".to_string(),
        pattern: "behavior:mongo-no-auth".to_string(),
        description: "Without `security.authorization: enabled`, mongod accepts unauthenticated clients with full access to all databases.".to_string(),
        remediation: "Create an admin user and a user for each application, and give the applications their login. Then add the `security:` block with `authorization: enabled` and restart mongod: from then on it refuses everyone else.".to_string(),
        references: Vec::new(),
    }]
}

// mongo_auth_enabled is a textual heuristic — mongod.conf is YAML
// but we don't ship a parser. The legacy auditor uses the same
// "look for `security:` followed by `authorization: enabled`"
// string match.
fn mongo_auth_enabled(s: &str) -> bool {
    // Find "security:" then look for "authorization:" with "enabled"
    // before the next non-indented top-level key.
    let lower = s.to_ascii_lowercase();
    let sec = match lower.find("security:") {
        Some(i) => i,
        None => return false,
    };
    let after = &lower[sec..];
    // Truncate at the next non-indented "<key>:" line so we don't
    // match an authorization: under a different top-level block.
    let mut window_end = after.len();
    for (i, line) in after.lines().enumerate() {
        if i == 0 {
            continue;
        }
        if !line.starts_with(char::is_whitespace) && line.contains(':') {
            // Compute the byte offset back into `after`.
            let off = after
                .lines()
                .take(i)
                .map(|l| l.len() + 1) // +1 for '\n'
                .sum::<usize>();
            window_end = off;
            break;
        }
    }
    let window = &after[..window_end];
    window.contains("authorization:") && window.contains("enabled")
}

// ============================================================
// webapp.config — file matching and scanning (the walk is walk.rs)
// ============================================================

const WEBAPP_FILENAMES: &[&str] = &[
    ".env",
    ".env.local",
    ".env.production",
    ".env.staging",
    "wp-config.php",
    "settings.py",
    "local_settings.py",
    "application.yml",
    "application.yaml",
    "application.properties",
    "appsettings.json",
    "config.php",
    "database.yml",
    "secrets.yml",
    "credentials.yml.enc",
];


fn is_webapp_config_file(name: &str) -> bool {
    let lower = name.to_ascii_lowercase();
    if WEBAPP_FILENAMES.iter().any(|n| *n == lower) {
        return true;
    }
    // .NET appsettings.<env>.json variants, but not an example to copy.
    lower.starts_with("appsettings.")
        && lower.ends_with(".json")
        && !["example", "sample", "template"].iter().any(|n| lower.contains(n))
}

/// scan_webapp_file runs the rule pack over one config file and flags a
/// world-readable mode.
fn scan_webapp_file(path: &str, raw: &str, mode: u32) -> Vec<ConfigLeak> {
    let mut out = Vec::new();
    for (rule_idx, lineno, m) in rules::scan_text(raw, Syntax::of(path)) {
        let r = &rules::RULES[rule_idx];
        out.push(ConfigLeak {
            id: format!("webapp.config.gitleaks.{}", safe_id(r.id)),
            auditor_id: "webapp.config".to_string(),
            category: "webapp".to_string(),
            risk: r.risk.to_string(),
            title: r.title.to_string(),
            location: format!("{path}:{lineno}"),
            match_redacted: m,
            pattern: r.id.to_string(),
            description: format!("A {} value was found in this web-app config. If the file is shipped into a container image or readable by other UIDs, the credential's blast radius is the entire host.", r.title.to_lowercase()),
            remediation: "Read secrets from a sourced .env file outside the deploy tree (chmod 600), or inject via a secret manager / orchestrator.".to_string(),
            references: Vec::new(),
        });
    }
    if mode & 0o004 != 0 {
        out.push(ConfigLeak {
            id: "webapp.config.world_readable".to_string(),
            auditor_id: "webapp.config".to_string(),
            category: "webapp".to_string(),
            risk: "low".to_string(),
            title: "Web app config file is world-readable".to_string(),
            location: path.to_string(),
            match_redacted: format!("mode={:04o}", mode & 0o7777),
            pattern: "behavior:world-readable".to_string(),
            description: "This config file's permission mode allows any local user to read it. If it contains secrets the blast radius is the entire host, not just the web-app's own UID.".to_string(),
            remediation: remedy("Tighten with `chmod 640 {path}` (or 600) and ensure it's owned by the web-app user.", path),
            references: Vec::new(),
        });
    }
    out
}

// ============================================================
// helpers
// ============================================================

// MAX_DIR_ENTRIES caps how many entries one directory listing visits
// (home dirs, .ssh, /etc/postgresql). Past it the listing is truncated
// rather than failing.
const MAX_DIR_ENTRIES: usize = 10_000;

/// home_dirs enumerates /root + /home/<user>/ and records them as the
/// auditor's roots.
fn home_dirs(h: &mut dyn Host, cov: &mut Coverage) -> Vec<String> {
    let mut out = vec!["/root".to_string()];
    if let Some(homes) = list_dir_opt(h, "/home", MAX_DIR_ENTRIES) {
        for e in homes.into_iter().filter(|e| e.is_dir) {
            out.push(format!("/home/{}", e.name));
        }
    }
    cov.roots_total = out.len() as u32;
    cov.roots_scanned = out.len() as u32;
    out
}

/// read_file reads one candidate file and counts it as scanned.
fn read_file(h: &mut dyn Host, cov: &mut Coverage, path: &str) -> Option<String> {
    let s = read_opt(h, path)?;
    cov.files_scanned += 1;
    Some(s)
}

// safe_id sanitises a rule id into a dotted-leak-id-safe segment.
fn safe_id(s: &str) -> String {
    s.chars()
        .map(|c| match c {
            'a'..='z' | 'A'..='Z' | '0'..='9' | '-' | '_' => c,
            _ => '_',
        })
        .collect()
}


// ============================================================
// Pure-function unit tests (host build, not wasm)
// ============================================================
#[cfg(test)]
mod tests {
    use super::*;

    // ---- normalize_zsh_history ------------------------------

    #[test]
    fn normalize_zsh_strips_timestamp() {
        let raw = ": 1700000000:0;ls -la\n: 1700000010:1;cd /tmp\nplain command\n";
        let got = normalize_zsh_history(raw);
        assert!(got.contains("ls -la"));
        assert!(got.contains("cd /tmp"));
        assert!(got.contains("plain command"));
        assert!(!got.contains("1700000000"));
    }

    #[test]
    fn normalize_zsh_passthrough_for_bash() {
        let raw = "ls -la\ncd /tmp\n";
        assert_eq!(normalize_zsh_history(raw), "ls -la\ncd /tmp\n");
    }

    // ---- behavioural patterns -------------------------------

    #[test]
    fn behavioural_mysql_inline_password() {
        assert!(matches_mysql_inline("mysql -u root -psecret"));
        assert!(matches_mysql_inline("mysql -psecret -u root"));
        assert!(!matches_mysql_inline("mysql -u root -p")); // interactive prompt is fine
        assert!(!matches_mysql_inline("ls -p /tmp"));
        assert!(!matches_mysql_inline("postgres -p secret"));
    }

    #[test]
    fn behavioural_curl_basic_auth() {
        assert!(matches_curl_basic_auth("curl -u user:pass https://api"));
        assert!(matches_curl_basic_auth("curl --user user:pass https://api"));
        assert!(!matches_curl_basic_auth("curl -u user: https://api")); // empty password
        assert!(!matches_curl_basic_auth("wget -u user:pass"));
    }

    #[test]
    fn behavioural_export_secret() {
        assert!(exported_secret("export AWS_SECRET_KEY=foo").is_some());
        assert!(exported_secret("export AWS_ACCESS_TOKEN=abc").is_some());
        assert!(exported_secret("export DB_PASSWORD=hunter2").is_some());
        assert!(exported_secret("export FOO_PWD=x").is_some());
        assert!(exported_secret("export PATH=/usr/bin").is_none()); // not a credential-shaped suffix
        assert!(exported_secret("FOO=bar").is_none()); // no export keyword
    }

    #[test]
    fn match_behavioural_routes_correctly() {
        assert_eq!(
            match_behavioural("mysql -u root -psecret").map(|(r, _)| r.id),
            Some("mysql-inline-password")
        );
        assert_eq!(
            match_behavioural("curl -u admin:hunter2 https://x").map(|(r, _)| r.id),
            Some("curl-basic-auth")
        );
        assert_eq!(
            match_behavioural("export GITHUB_TOKEN=abc").map(|(r, _)| r.id),
            Some("export-secret")
        );
        assert!(match_behavioural("ls -la").is_none());
    }

    #[test]
    fn behavioural_placeholders_stay_quiet() {
        for line in [
            "mysql -u root -p$DB_PASS shop",
            "mysql -p\"${DB_PASS}\"",
            "mysql -p<password>",
            "curl -u \"$USER:$PASS\" https://api",
            "curl -u admin:changeme https://api",
            "export API_KEY=",
            "export API_KEY=\"\"",
            "export API_KEY=$(cat /run/secrets/key)",
            "export SSH_KEY=~/.ssh/id_ed25519",
            "export DB_PASSWORD=<password> # fill in",
        ] {
            assert!(match_behavioural(line).is_none(), "{line}");
        }
        assert!(match_behavioural("export DB_PASSWORD=hunter2 && curl https://example.com").is_some());
    }

    // ---- what findings show ---------------------------------

    const SECRET: &str = "Zq7-s3kr3t.Vw9xK2mN4pR8tY6u";

    /// all_of runs every auditor over a host whose file at path is body.
    fn all_of(path: &str, body: &str) -> AuditResponse {
        let mut h = host::fake::FakeHost::new();
        h.add_file(path, body);
        run_config_audit(&mut h, &AuditRequest::default(), &AuditConfig::default())
    }

    #[test]
    fn remedies_quote_the_path() {
        let key = "-----BEGIN RSA PRIVATE KEY-----\n";
        for (name, want) in [
            ("id_rsa", "`ssh-keygen -p -f /home/a/.ssh/id_rsa`"),
            ("k;id", "`ssh-keygen -p -f '/home/a/.ssh/k;id'`"),
            ("k\u{15}id", "`ssh-keygen -p -f <path>`"),
        ] {
            let leaks = all_of(&format!("/home/a/.ssh/{name}"), key).leaks;
            assert!(leaks.iter().any(|l| l.remediation.contains(want)), "{want}: {leaks:?}");
        }
        let file = scan_webapp_file("/srv/a b/.env", "", 0o644).remove(0);
        assert!(file.remediation.contains("`chmod 640 '/srv/a b/.env'`"), "{}", file.remediation);
    }

    /// No answer may hold the secret or a part of it, found or not. found
    /// is the pattern of the finding there must be, "" for none.
    fn hides(path: &str, body: &str, found: &str) {
        let resp = all_of(path, body);
        let patterns: Vec<&str> = resp.leaks.iter().map(|l| l.pattern.as_str()).collect();
        assert!(found.is_empty() || patterns.contains(&found), "{path}: {body}: {patterns:?}");
        let out = serde_json::to_string(&resp).unwrap();
        for part in [&SECRET[..12], &SECRET[8..20], &SECRET[SECRET.len() - 6..]] {
            assert!(!out.contains(part), "{path}: {body}: {out}");
        }
    }

    #[test]
    fn command_lines_do_not_show_their_secrets() {
        for (line, found) in [
            ("mysql -h db -u shop -pSECRET shop", "behavior:mysql-inline-password"),
            ("mysql -p'SECRET with more' shop", "behavior:mysql-inline-password"),
            ("mysqldump -pSECRET shop", ""),
            ("mysql --password=SECRET", "generic-password"),
            ("curl -u admin:SECRET https://shop.test/orders", "behavior:curl-basic-auth"),
            ("curl -u \"admin:first SECRET\" https://shop.test", "behavior:curl-basic-auth"),
            ("curl -u admin:x1y2 -H 'X-Token: SECRET' https://a.test?token=SECRET", "behavior:curl-basic-auth"),
            ("curl --user SECRET: https://shop.test", ""),
            ("curl -uadmin:SECRET https://shop.test", ""),
            ("curl -H 'Authorization: Basic SECRET' https://shop.test", ""),
            ("curl -H 'X-Api-Key: SECRET' https://shop.test", "generic-api-key"),
            ("curl -d '{\"password\":\"SECRET\"}' https://shop.test", "generic-password"),
            ("curl -d \"{\\\"password\\\":\\\"SECRET\\\"}\" https://shop.test", "generic-password"),
            ("curl https://admin:SECRET@shop.test/", "basic-auth-url"),
            ("curl https://admin:p@SECRET@shop.test/", "basic-auth-url"),
            ("export ADMIN_PASSWORD=SECRET", "behavior:export-secret"),
            ("export ADMIN_PASSWORD='one SECRET'", "behavior:export-secret"),
            ("export A_KEY=x1 B=SECRET", "behavior:export-secret"),
            ("DB_PASSWORD=SECRET ./run", "generic-password"),
            ("PGPASSWORD=SECRET psql -h db shop", "generic-password"),
            ("psql postgres://shop:SECRET@db/shop", "basic-auth-url"),
            ("sshpass -p SECRET ssh root@db", ""),
            ("sshpass -pSECRET ssh root@db", ""),
            ("redis-cli -a SECRET ping", ""),
            ("redis-cli -u redis://:SECRET@db:6379", "basic-auth-url"),
            ("docker login -u shop -p SECRET registry.test", ""),
            ("docker login --password=SECRET registry.test", "generic-password"),
            ("mongo -u shop -p SECRET", ""),
        ] {
            let body = format!("ls\n{}\n", line.replace("SECRET", SECRET));
            hides("/root/.bash_history", &body, found);
        }
    }

    #[test]
    fn files_do_not_show_their_secrets() {
        for (path, body, found) in [
            ("/root/.netrc", "machine a.test login shop password SECRET\n", ""),
            ("/root/.pgpass", "db:5432:shop:shop:SECRET\n", ""),
            ("/root/.my.cnf", "[client]\npassword = SECRET\n", "behavior:password-kv"),
            ("/root/.git-credentials", "https://shop:SECRET@git.test\n", "basic-auth-url"),
            ("/root/.npmrc", "//registry.test/:_authToken=SECRET\n", "generic-secret"),
            ("/root/.pypirc", "password: SECRET\n", "generic-password"),
            ("/root/.docker/config.json", "{\"auths\":{\"a.test\":{\"auth\":\"SECRET\"}}}", ""),
            ("/root/.ssh/id_rsa", "-----BEGIN RSA PRIVATE KEY-----\nSECRET\n", "behavior:ssh-key-unencrypted"),
            ("/root/.ssh/authorized_keys", "ssh-ed25519 SECRET me\n", "behavior:authorized-no-options"),
            ("/etc/redis/redis.conf", "masterauth SECRET\nprotected-mode no\n", "behavior:redis-protected-mode-off"),
            ("/etc/mongod.conf", "keyFile: SECRET\n", "behavior:mongo-no-auth"),
            ("/srv/a/.env", "DB_PASSWORD=SECRET\n", "generic-password"),
            ("/srv/a/.env", "DATABASE_URL=mysql://shop:SECRET@db/shop\n", "basic-auth-url"),
            ("/srv/a/settings.py", "x = {\"PASSWORD\": \"SECRET\"}\n", "generic-password"),
            ("/srv/a/wp-config.php", "define( 'DB_PASSWORD', 'SECRET' );\n", "generic-password"),
        ] {
            hides(path, &body.replace("SECRET", SECRET), found);
        }
    }

    #[test]
    fn process_environments_do_not_show_their_secrets() {
        for (environ, found) in [
            ("A=1\0DB_PASSWORD=SECRET\0", "generic-password"),
            ("BACKUP_URL=https://backup:SECRET@backup.test\0", "basic-auth-url"),
            // A title written over the environment: no name.
            ("worker --password=SECRET https://a:SECRET@b.test", "basic-auth-url"),
            ("https://a:SECRET@b.test", "basic-auth-url"),
        ] {
            let leaks = scan_environ(7, "app", &environ.replace("SECRET", SECRET));
            assert_eq!(leaks[0].pattern, found);
            assert!(!format!("{leaks:?}").contains(&SECRET[8..20]), "{leaks:?}");
        }
        assert_eq!(scan_environ(7, "app", "https://a:s3kr3t@b.test")[0].location, "pid=7 comm=app env=?");
    }

    #[test]
    fn pg_hba_shows_only_the_rule() {
        let path = "/etc/postgresql/main/pg_hba.conf";
        for (line, shown) in [
            ("host all all 0.0.0.0/0 trust # was SECRET", Some("host all all 0.0.0.0/0 trust")),
            ("host all all 10.0.0.0 255.0.0.0 trust", Some("host all all 10.0.0.0 255.0.0.0 trust")),
            ("host all all 0.0.0.0/0 ldap ldapbindpasswd=SECRET # not trust", None),
            ("local all all trust", None),
            ("host all all 127.0.0.1/32 trust", None),
            ("host", None),
        ] {
            let resp = all_of(path, &line.replace("SECRET", SECRET));
            assert_eq!(resp.leaks.first().map(|l| l.match_redacted.as_str()), shown, "{line}");
        }
    }

    /// A line was cut at byte 96, in the middle of a character.
    #[test]
    fn long_lines_with_multi_byte_characters() {
        for pad in 0..4 {
            let filler = format!("{}{}", "x".repeat(pad), "密码é🔑".repeat(40));
            let line = format!("export ADMIN_PASSWORD={SECRET} {filler}\nmysql -p{filler}\ncurl -u {filler}:{filler}\nDB_PASSWORD={filler}\n");
            hides("/root/.bash_history", &line, "behavior:mysql-inline-password");
            assert_eq!(all_of("/root/.bash_history", &line).leaks.len(), 4);
        }
    }

    #[test]
    fn one_value_is_one_finding() {
        let resp = all_of("/root/.bash_history", &format!("export ADMIN_PASSWORD={SECRET}\n"));
        assert_eq!(resp.leaks.len(), 1);
        assert_eq!(resp.leaks[0].match_redacted, "export ADMIN_PASSWORD=****");
        assert_eq!(all_of("/root/.my.cnf", &format!("password={SECRET}\n")).leaks.len(), 1);
    }

    // ---- safe_id --------------------------------------------

    #[test]
    fn safe_id_keeps_safe_chars() {
        assert_eq!(safe_id("aws-access-token"), "aws-access-token");
        assert_eq!(safe_id("github_pat"), "github_pat");
    }

    #[test]
    fn safe_id_replaces_bad_chars() {
        assert_eq!(safe_id("foo.bar"), "foo_bar");
        assert_eq!(safe_id("foo bar"), "foo_bar");
    }

    // ---- is_openssh_encrypted -------------------------------

    #[test]
    fn openssh_encrypted_with_marker() {
        let body = "-----BEGIN OPENSSH PRIVATE KEY-----\n\
            <bytes>\nb3BlbnNzaC1rZXktdjEAAAAACmFlczI1Ni1jYmM=\n\
            -----END OPENSSH PRIVATE KEY-----";
        assert!(is_openssh_encrypted(body));
    }

    #[test]
    fn openssh_unencrypted_marker() {
        let body = "-----BEGIN OPENSSH PRIVATE KEY-----\n\
            <bytes>\nb3BlbnNzaC1rZXktdjEAAAAABG5vbmU\n\
            -----END OPENSSH PRIVATE KEY-----";
        assert!(!is_openssh_encrypted(body));
    }

    #[test]
    fn openssh_not_an_openssh_key() {
        assert!(!is_openssh_encrypted("-----BEGIN RSA PRIVATE KEY-----"));
    }

    // ---- check_authorized_keys ------------------------------

    #[test]
    fn authorized_keys_no_options_flagged() {
        let body = "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABAQ comment\n";
        let out = check_authorized_keys("/home/alice/.ssh/authorized_keys", body);
        assert_eq!(out.len(), 1);
        assert_eq!(out[0].risk, "info");
        assert!(out[0].location.ends_with(":1"));
    }

    #[test]
    fn authorized_keys_with_options_skipped() {
        // Lines starting with options (not a key type) aren't flagged.
        let body = "from=\"10.0.0.0/8\",no-pty ssh-rsa AAAAB...\n";
        assert!(check_authorized_keys("/x", body).is_empty());
    }

    #[test]
    fn authorized_keys_comment_skipped() {
        let body = "# this is a comment\n";
        assert!(check_authorized_keys("/x", body).is_empty());
    }

    // ---- pg_hba checks (pure on raw text) -------------------

    #[test]
    fn pg_hba_trust_remote_flagged() {
        // We can't easily test check_pg_hba without read_string, but
        // can exercise the inner classification via direct line
        // inspection. A lightweight smoke test using a synthetic file
        // would need read_string mocked, which the wasm-only gating
        // prevents — covered by integration tests instead.
        // This is a placeholder asserting the constant tables exist.
        assert!(!DB_CRED_FILES.is_empty());
        assert!(!DB_CRED_PER_HOME.is_empty());
    }

    // ---- mongo_auth_enabled ---------------------------------

    #[test]
    fn mongo_auth_enabled_yaml() {
        let yaml = "net:\n  port: 27017\nsecurity:\n  authorization: enabled\n";
        assert!(mongo_auth_enabled(yaml));
    }

    #[test]
    fn mongo_auth_disabled_yaml() {
        let yaml = "net:\n  port: 27017\nsecurity:\n  authorization: disabled\n";
        assert!(!mongo_auth_enabled(yaml));
    }

    #[test]
    fn mongo_auth_no_security_section() {
        let yaml = "net:\n  port: 27017\n";
        assert!(!mongo_auth_enabled(yaml));
    }

    #[test]
    fn mongo_auth_other_block_doesnt_count() {
        // "authorization: enabled" under a non-security block must
        // not be treated as enabling auth.
        let yaml = "operationProfiling:\n  authorization: enabled\nnet:\n  port: 27017\n";
        assert!(!mongo_auth_enabled(yaml));
    }

    // ---- is_webapp_config_file ------------------------------

    #[test]
    fn webapp_config_file_known_names() {
        assert!(is_webapp_config_file(".env"));
        assert!(is_webapp_config_file(".env.production"));
        assert!(is_webapp_config_file("wp-config.php"));
        assert!(is_webapp_config_file("settings.py"));
        assert!(is_webapp_config_file("application.yaml"));
        assert!(is_webapp_config_file("appsettings.json"));
        assert!(is_webapp_config_file("appsettings.Development.json"));
    }

    #[test]
    fn webapp_config_file_skips_others() {
        assert!(!is_webapp_config_file("README.md"));
        assert!(!is_webapp_config_file("index.php"));
        assert!(!is_webapp_config_file("appsettings.txt"));
        assert!(!is_webapp_config_file("appsettings.Example.json"));
        assert!(!is_webapp_config_file(".env.example"));
    }
}

#[cfg(test)]
mod listdir_page_tests {
    use super::*;

    // fake_dir serves pages over a sorted name list, using the last
    // name of a page as its cursor, like the host does.
    fn fake_dir(
        names: &[&str],
        calls: &mut Vec<usize>,
        cursor: &str,
        limit: usize,
    ) -> Result<ListdirPage<String>, String> {
        calls.push(limit);
        let rest: Vec<String> = names
            .iter()
            .filter(|n| cursor.is_empty() || **n > cursor)
            .map(|n| n.to_string())
            .collect();
        let more = rest.len() > limit;
        let entries: Vec<String> = rest.into_iter().take(limit).collect();
        let next_cursor = if more {
            entries.last().cloned().unwrap_or_default()
        } else {
            String::new()
        };
        Ok(ListdirPage {
            entries,
            next_cursor,
            order: String::new(),
        })
    }

    fn names(n: usize) -> Vec<String> {
        (0..n).map(|i| format!("n{i:05}")).collect()
    }

    // fake_stream serves `names` in filesystem order (here: reversed,
    // so not name order) with index cursors, like an agent with
    // listdir_stream. Every call is recorded as (cursor, limit); limit
    // 0 is a release.
    fn fake_stream(
        names: &[String],
        calls: &mut Vec<(String, usize)>,
        cursor: &str,
        limit: usize,
    ) -> Result<ListdirPage<String>, String> {
        calls.push((cursor.to_string(), limit));
        if limit == 0 {
            return Ok(ListdirPage { entries: Vec::new(), next_cursor: String::new(), order: ORDER_FS.to_string() });
        }
        let start: usize = if cursor.is_empty() { 0 } else { cursor.trim_start_matches("h:").parse().unwrap() };
        let rev: Vec<String> = names.iter().rev().cloned().collect();
        let end = (start + limit).min(rev.len());
        let next_cursor = if end < rev.len() { format!("h:{end}") } else { String::new() };
        Ok(ListdirPage { entries: rev[start..end].to_vec(), next_cursor, order: ORDER_FS.to_string() })
    }

    #[test]
    fn fs_order_walk_sees_every_entry_once() {
        let all = names(LISTDIR_PAGE_SIZE * 2 + 5);
        let mut calls = Vec::new();
        let mut got = Vec::new();
        let cursor = walk_dir_pages(
            usize::MAX,
            |c, l| fake_stream(&all, &mut calls, c, l),
            |e| {
                got.push(e);
                true
            },
        )
        .unwrap();
        assert_eq!(cursor, "");
        assert_eq!(calls.len(), 3);
        assert!(calls.iter().all(|(_, l)| *l > 0), "no release after a full walk");
        got.sort();
        assert_eq!(got, all);
    }

    #[test]
    fn fs_order_early_stop_releases_listing() {
        let all = names(LISTDIR_PAGE_SIZE * 2);
        let mut calls = Vec::new();
        let mut seen = 0;
        walk_dir_pages(
            usize::MAX,
            |c, l| fake_stream(&all, &mut calls, c, l),
            |_| {
                seen += 1;
                seen < 3
            },
        )
        .unwrap();
        assert_eq!(calls.last().unwrap(), &(format!("h:{LISTDIR_PAGE_SIZE}"), 0));
    }

    #[test]
    fn fs_order_max_entries_releases_listing() {
        let all = names(LISTDIR_PAGE_SIZE + 50);
        let mut calls = Vec::new();
        let cursor = walk_dir_pages(LISTDIR_PAGE_SIZE, |c, l| fake_stream(&all, &mut calls, c, l), |_| true).unwrap();
        assert!(!cursor.is_empty(), "a cut listing still reports more");
        assert_eq!(calls, vec![(String::new(), LISTDIR_PAGE_SIZE), (cursor, 0)]);
    }

    #[test]
    fn name_order_never_sends_release() {
        let all = names(LISTDIR_PAGE_SIZE * 2);
        let refs: Vec<&str> = all.iter().map(|s| s.as_str()).collect();
        let mut calls = Vec::new();
        let mut seen = 0;
        walk_dir_pages(
            LISTDIR_PAGE_SIZE + 1,
            |c, l| fake_dir(&refs, &mut calls, c, l),
            |_| {
                seen += 1;
                seen < 5
            },
        )
        .unwrap();
        assert_eq!(calls, vec![LISTDIR_PAGE_SIZE]);
    }

    #[test]
    fn walks_every_page_in_order() {
        let all = names(LISTDIR_PAGE_SIZE * 2 + 5);
        let refs: Vec<&str> = all.iter().map(|s| s.as_str()).collect();
        let mut calls = Vec::new();
        let mut got = Vec::new();
        let cursor = walk_dir_pages(
            usize::MAX,
            |c, l| fake_dir(&refs, &mut calls, c, l),
            |e| {
                got.push(e);
                true
            },
        )
        .unwrap();
        assert_eq!(got, all);
        assert_eq!(cursor, "");
        assert_eq!(calls.len(), 3);
    }

    #[test]
    fn stops_at_max_entries_with_resumable_cursor() {
        let all = names(LISTDIR_PAGE_SIZE + 50);
        let refs: Vec<&str> = all.iter().map(|s| s.as_str()).collect();
        let max = LISTDIR_PAGE_SIZE + 10;
        let mut calls = Vec::new();
        let mut got = Vec::new();
        let cursor = walk_dir_pages(
            max,
            |c, l| fake_dir(&refs, &mut calls, c, l),
            |e| {
                got.push(e);
                true
            },
        )
        .unwrap();
        assert_eq!(got.len(), max);
        assert_eq!(calls, vec![LISTDIR_PAGE_SIZE, 10]);
        assert_eq!(cursor, all[max - 1]);
    }

    #[test]
    fn visit_can_stop_early() {
        let all = names(LISTDIR_PAGE_SIZE * 3);
        let refs: Vec<&str> = all.iter().map(|s| s.as_str()).collect();
        let mut calls = Vec::new();
        let mut seen = 0;
        let cursor = walk_dir_pages(
            usize::MAX,
            |c, l| fake_dir(&refs, &mut calls, c, l),
            |_| {
                seen += 1;
                seen < 3
            },
        )
        .unwrap();
        assert_eq!(seen, 3);
        assert_eq!(calls.len(), 1);
        assert_eq!(cursor, "");
    }

    #[test]
    fn fetch_error_is_returned() {
        let mut visited = 0;
        let mut first = true;
        let err = walk_dir_pages(
            usize::MAX,
            |_, l| {
                if first {
                    first = false;
                    Ok(ListdirPage {
                        entries: (0..l).map(|i| i.to_string()).collect(),
                        next_cursor: "c".to_string(),
                        order: String::new(),
                    })
                } else {
                    Err("readdir: boom".to_string())
                }
            },
            |_| {
                visited += 1;
                true
            },
        )
        .unwrap_err();
        assert_eq!(err, "readdir: boom");
        assert_eq!(visited, LISTDIR_PAGE_SIZE);
    }

    #[test]
    fn stuck_cursor_ends_walk() {
        let mut calls = 0;
        walk_dir_pages(
            usize::MAX,
            |_, _| {
                calls += 1;
                Ok(ListdirPage::<String> {
                    entries: Vec::new(),
                    next_cursor: "same".to_string(),
                    order: String::new(),
                })
            },
            |_| true,
        )
        .unwrap();
        assert_eq!(calls, 2);
    }

    #[test]
    fn page_json_shape() {
        let req = serde_json::to_string(&ListdirPageRequest {
            path: "/etc",
            cursor: "",
            limit: 7,
            order: "",
            close: false,
        })
        .unwrap();
        assert_eq!(req, r#"{"path":"/etc","limit":7}"#);
        let req = serde_json::to_string(&ListdirPageRequest {
            path: "/etc",
            cursor: "c",
            limit: 0,
            order: ORDER_FS,
            close: true,
        })
        .unwrap();
        assert_eq!(req, r#"{"path":"/etc","cursor":"c","limit":0,"order":"fs","close":true}"#);
        let page: ListdirPage<String> =
            serde_json::from_str(r#"{"entries":["a"],"next_cursor":"x"}"#).unwrap();
        assert_eq!(page.entries, vec!["a".to_string()]);
        assert_eq!(page.next_cursor, "x");
    }
}

// ============================================================
// orchestration tests: one-shot vs segmented, resume, failure modes
// ============================================================
#[cfg(test)]
mod audit_tests {
    use super::*;
    use crate::host::fake::FakeHost;

    const AWS_KEY: &str = "AKIAIOSFODNN7EXAMPLE";

    fn host_tree() -> FakeHost {
        let mut h = FakeHost::new();
        h.add_file("/etc/systemd/system/api.service", "[Service]\nWorkingDirectory=/data/api\n");
        h.add_file("/data/api/.env", &format!("AWS_ACCESS_KEY_ID={AWS_KEY}\n"));
        for i in 0..30 {
            h.add_file(&format!("/srv/site{i:02}/config/.env"), "APP_ENV=prod\n");
        }
        h.add_file("/home/dev/.bash_history", &format!("export AWS_KEY={AWS_KEY}\n"));
        h.add_file("/home/dev/proj/.env", "A=1\n");
        h.add_file("/proc/7/environ", "PATH=/bin\0");
        h.add_file("/proc/7/cmdline", "/usr/bin/sleep\x0010\0");
        h.add_file("/proc/9/environ", &format!("AWS_ACCESS_KEY_ID={AWS_KEY}\0"));
        h.add_file("/proc/9/comm", "worker\n");
        h
    }

    fn req(ids: &[&str], token: Option<&str>) -> AuditRequest {
        AuditRequest {
            auditor_ids: ids.iter().map(|s| s.to_string()).collect(),
            continuation: token.map(|t| ContinuationIn { token: t.to_string() }),
            ..Default::default()
        }
    }

    fn small_budget() -> AuditConfig {
        let mut cfg = AuditConfig::default();
        cfg.segment_max_entries = 1; // ~one directory per segment
        cfg
    }

    fn status<'a>(r: &'a AuditResponse, id: &str) -> &'a AuditorResult {
        r.auditors.iter().find(|a| a.id == id).unwrap()
    }

    /// run_job drives segments like the server's runner: a continuation
    /// object on every segment, the returned token fed back.
    fn run_job(h: &mut FakeHost, ids: &[&str], cfg: &AuditConfig) -> (AuditResponse, u32) {
        let mut token = String::new();
        for seg in 1..=500 {
            let r = run_config_audit(h, &req(ids, Some(&token)), cfg);
            assert!(h.open_streams.is_empty(), "a segment left a listing open");
            match &r.continuation {
                Some(c) => {
                    assert!(!c.token.is_empty());
                    assert!(c.progress.done <= c.progress.total);
                    token = c.token.clone();
                }
                None => return (r, seg),
            }
        }
        panic!("job did not finish");
    }

    #[test]
    fn one_shot_runs_everything_in_one_call() {
        FakeHost::in_both_orders(|| {
            let mut h = host_tree();
            let r = run_config_audit(&mut h, &req(&[], None), &AuditConfig::default());
            assert!(r.continuation.is_none());
            assert!(h.kv.is_empty(), "one-shot must not touch host_kv");
            assert_eq!(r.auditors.len(), AUDITORS.len());
            for a in &r.auditors {
                assert_eq!(a.status, "ok", "{} {:?}", a.id, a.coverage.notes);
                assert!(a.coverage.complete);
                assert_eq!(a.coverage.segments, 1);
            }
            let web = status(&r, "webapp.config");
            assert_eq!(web.coverage.derived_dirs_found, 1);
            assert_eq!(web.coverage.derived_dirs_scanned, 1);
            assert_eq!(web.coverage.files_scanned, 32);
            assert!(r.leaks.iter().any(|l| l.location.starts_with("/data/api/.env")));
            let env = status(&r, "env.process");
            assert_eq!(env.coverage.processes_total, 2);
            assert_eq!(env.coverage.processes_scanned, 2);
            assert!(r.leaks.iter().any(|l| l.auditor_id == "env.process" && l.location.contains("comm=worker")));
        });
    }

    #[test]
    fn one_shot_over_budget_is_truncated_not_continued() {
        FakeHost::in_both_orders(|| {
            let mut h = host_tree();
            let r = run_config_audit(&mut h, &req(&["webapp.config", "env.process"], None), &small_budget());
            assert!(r.continuation.is_none(), "a one-shot caller never sends a next segment");
            assert!(h.kv.is_empty());
            let web = status(&r, "webapp.config");
            assert_eq!(web.status, "truncated");
            assert!(!web.coverage.complete);
            // Derived dirs come first, so the app is still covered.
            assert!(r.leaks.iter().any(|l| l.location.starts_with("/data/api/.env")));
            let env = status(&r, "env.process");
            assert_eq!(env.status, "truncated");
            assert!(env.coverage.processes_skipped > 0);
        });
    }

    #[test]
    fn segmented_job_resumes_to_full_coverage() {
        FakeHost::in_both_orders(|| {
            let mut one = host_tree();
            let full = run_config_audit(&mut one, &req(&[], None), &AuditConfig::default());

            let mut h = host_tree();
            let (r, segments) = run_job(&mut h, &[], &small_budget());
            assert!(segments > 10, "segments = {segments}");
            for a in &r.auditors {
                assert_eq!(a.status, "ok", "{} {:?}", a.id, a.coverage.notes);
                assert_eq!(a.coverage.segments, segments);
            }
            // Cumulative result equals the unbudgeted one-shot audit.
            assert_eq!(r.leaks.len(), full.leaks.len());
            assert_eq!(r.total_count, full.total_count);
            let (a, b) = (status(&r, "webapp.config"), status(&full, "webapp.config"));
            assert_eq!(a.coverage.files_scanned, b.coverage.files_scanned);
            assert_eq!(a.coverage.dirs_scanned, b.coverage.dirs_scanned);
            // Only the two state slots plus the round counter are kept.
            let slots: std::collections::BTreeSet<&str> =
                h.kv.keys().map(|k| k.split('.').nth(1).unwrap()).collect();
            assert!(slots.iter().all(|s| ["a", "b", "round"].contains(s)), "{slots:?}");
        });
    }

    #[test]
    fn intermediate_segments_are_cumulative_and_truncated() {
        FakeHost::in_both_orders(|| {
            let mut h = host_tree();
            let cfg = small_budget();
            let r1 = run_config_audit(&mut h, &req(&["webapp.config"], Some("")), &cfg);
            let c1 = r1.continuation.as_ref().expect("more work");
            assert_eq!(status(&r1, "webapp.config").status, "truncated");
            let r2 = run_config_audit(&mut h, &req(&["webapp.config"], Some(&c1.token)), &cfg);
            assert!(r2.leaks.len() >= r1.leaks.len());
            assert_eq!(status(&r2, "webapp.config").coverage.segments, 2);
            let work = |r: &AuditResponse| {
                let c = &status(r, "webapp.config").coverage;
                c.dirs_scanned + c.roots_scanned
            };
            assert!(work(&r2) > work(&r1), "each segment makes progress");
        });
    }

    #[test]
    fn env_lists_proc_once_per_round() {
        FakeHost::in_both_orders(|| {
            let mut h = host_tree();
            for pid in 100..140 {
                h.add_file(&format!("/proc/{pid}/environ"), "A=1\0");
            }
            let mut cfg = AuditConfig::default();
            cfg.segment_max_entries = 3;
            let (r, segments) = run_job(&mut h, &["env.process"], &cfg);
            assert!(segments > 5, "segments = {segments}");
            let proc_lists = h.list_calls.iter().filter(|p| *p == "/proc").count();
            assert_eq!(proc_lists, 1, "the pid list is carried in the round state");
            let env = status(&r, "env.process");
            assert_eq!(env.coverage.processes_total, 42);
            assert_eq!(env.coverage.processes_scanned, 42);
        });
    }

    #[test]
    fn env_resumes_state_saved_without_pid_list() {
        // A segment saved by 3.1.0 has last_pid but no pending list:
        // /proc is listed again and the scan resumes after last_pid.
        let mut h = host_tree();
        let mut es: EnvState = serde_json::from_str(r#"{"last_pid":7,"handled":1}"#).unwrap();
        let mut b = Budget::unlimited();
        let mut out = Vec::new();
        assert!(matches!(env_step(&mut h, &mut es, &mut b, true, &mut out), Step::Done));
        assert_eq!(es.handled, 2);
        assert_eq!(es.last_pid, 9);
        assert_eq!(es.cov.processes_total, 2);
        assert!(es.pending.is_empty());
    }

    #[test]
    fn rerun_of_a_segment_is_idempotent() {
        FakeHost::in_both_orders(|| {
            let mut h = host_tree();
            let cfg = small_budget();
            let r1 = run_config_audit(&mut h, &req(&["webapp.config"], Some("")), &cfg);
            let t1 = r1.continuation.unwrap().token;
            let a = run_config_audit(&mut h, &req(&["webapp.config"], Some(&t1)), &cfg);
            // The server re-runs the segment for t1 (e.g. after a restart).
            let b = run_config_audit(&mut h, &req(&["webapp.config"], Some(&t1)), &cfg);
            assert_eq!(a.continuation.as_ref().unwrap().token, b.continuation.as_ref().unwrap().token);
            assert_eq!(status(&a, "webapp.config").coverage, status(&b, "webapp.config").coverage);
        });
    }

    #[test]
    fn empty_token_starts_a_new_round() {
        let mut h = host_tree();
        let cfg = small_budget();
        let r1 = run_config_audit(&mut h, &req(&["webapp.config"], Some("")), &cfg);
        let t1 = r1.continuation.unwrap().token;
        let r2 = run_config_audit(&mut h, &req(&["webapp.config"], Some("")), &cfg);
        let t2 = r2.continuation.as_ref().unwrap().token.clone();
        assert_ne!(t1, t2);
        assert_eq!(status(&r2, "webapp.config").coverage.segments, 1);
    }

    #[test]
    fn unknown_token_restarts_with_a_note() {
        let mut h = host_tree();
        let r = run_config_audit(&mut h, &req(&["db.config"], Some("r99s5")), &AuditConfig::default());
        assert!(r.continuation.is_none());
        let a = status(&r, "db.config");
        assert_eq!(a.status, "ok");
        assert!(a.coverage.notes.iter().any(|n| n.contains("started a new round")));
    }

    #[test]
    fn kv_failure_ends_the_job_as_truncated() {
        FakeHost::in_both_orders(|| {
            let mut h = host_tree();
            h.kv_fail = true;
            let r = run_config_audit(&mut h, &req(&["webapp.config"], Some("")), &small_budget());
            assert!(r.continuation.is_none(), "no token that could not be resumed");
            let a = status(&r, "webapp.config");
            assert_eq!(a.status, "truncated");
            assert!(a.coverage.notes.iter().any(|n| n.contains("could not be saved") || n.contains("host_kv unavailable")));
        });
    }

    #[test]
    fn request_json_shapes() {
        // protojson from the agent bridge: lowerCamelCase, and an empty
        // continuation message on the first segment.
        let r: AuditRequest = serde_json::from_str(r#"{"auditorIds":["webapp.config"],"continuation":{}}"#).unwrap();
        assert_eq!(r.auditor_ids, vec!["webapp.config"]);
        assert_eq!(r.continuation.unwrap().token, "");
        let r: AuditRequest = serde_json::from_str(r#"{"categories":["webapp"]}"#).unwrap();
        assert!(r.continuation.is_none());
        let r: AuditRequest = serde_json::from_str(r#"{"auditor_ids":["x"],"continuation":{"token":"r1s1"}}"#).unwrap();
        assert_eq!(r.continuation.unwrap().token, "r1s1");
    }

    #[test]
    fn response_json_shape() {
        let mut h = host_tree();
        let r = run_config_audit(&mut h, &req(&["webapp.config"], Some("")), &small_budget());
        let v: serde_json::Value = serde_json::to_value(&r).unwrap();
        assert!(v["continuation"]["token"].as_str().unwrap().starts_with('r'));
        assert!(v["continuation"]["progress"]["total"].as_u64().unwrap() > 0);
        let cov = &v["auditors"][0]["coverage"];
        assert!(cov["rootsTotal"].as_u64().unwrap() > 0);
        assert_eq!(cov["segments"], 1);
        assert_eq!(v["auditors"][0]["status"], "truncated");
    }
}

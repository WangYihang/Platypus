//! sys-security-windows: settings of a Windows host that make it easier to
//! attack, with the methods of sys-security. One PowerShell script reads them
//! all and changes nothing; checks.rs judges them.
//!
//! What could not be read is an error of its check, never a pass.

// The entry points and the host calls only exist on wasm32.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code))]

mod checks;
mod probe;

use checks::{Judged, CHECKS};
use probe::Probe;
use serde::{Deserialize, Serialize};

#[cfg(target_arch = "wasm32")]
mod entry_points {
    use extism_pdk::*;

    #[plugin_fn]
    pub fn security_scan(Json(req): Json<crate::ScanRequest>) -> FnResult<String> {
        let ran = powershell::run(include_str!("probe.ps1"), 80_000);
        let probe = powershell::answer(ran);
        Ok(serde_json::to_string(&crate::scan(&req, &probe))?)
    }

    #[plugin_fn]
    pub fn list_security_checks(_: ()) -> FnResult<String> {
        Ok(serde_json::to_string(&crate::list())?)
    }
}

/// ScanRequest is SecurityScanRequest: without a choice all checks run.
#[derive(Deserialize, Default)]
struct ScanRequest {
    #[serde(default, rename = "checkIds", alias = "check_ids")]
    check_ids: Vec<String>,
    #[serde(default)]
    categories: Vec<String>,
}

impl ScanRequest {
    fn wants(&self, id: &str, category: &str) -> bool {
        let has = |list: &[String], one: &str| list.is_empty() || list.iter().any(|x| x == one);
        has(&self.check_ids, id) && has(&self.categories, category)
    }
}

// The answers, as protojson has them.

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct Finding {
    id: &'static str,
    check_id: &'static str,
    category: &'static str,
    severity: &'static str,
    title: &'static str,
    description: &'static str,
    evidence: String,
    remediation: &'static str,
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct CheckResult {
    id: &'static str,
    category: &'static str,
    status: &'static str,
    error: String,
    finding_count: usize,
}

#[derive(Serialize)]
struct Scan {
    findings: Vec<Finding>,
    checks: Vec<CheckResult>,
}

#[derive(Serialize)]
struct AvailableCheck {
    id: &'static str,
    category: &'static str,
    applicable: bool,
    title: &'static str,
    description: &'static str,
}

#[derive(Serialize)]
struct List {
    checks: Vec<AvailableCheck>,
}

fn list() -> List {
    let checks = CHECKS.iter().map(|c| AvailableCheck {
        id: c.id,
        category: c.category,
        applicable: true,
        title: c.title,
        description: c.description,
    });
    List {
        checks: checks.collect(),
    }
}

fn scan(req: &ScanRequest, probe: &Result<Probe, String>) -> Scan {
    let mut out = Scan {
        findings: vec![],
        checks: vec![],
    };
    for c in CHECKS.iter().filter(|c| req.wants(c.id, c.category)) {
        let judged = match probe {
            Ok(p) => p
                .failed(c.part)
                .map_or_else(|| (c.judge)(p), Judged::NotKnown),
            Err(reason) => Judged::NotKnown(reason.clone()),
        };
        let (status, error, found) = match judged {
            Judged::Found(found) => ("ok", String::new(), found),
            Judged::NotApplicable => ("skipped", String::new(), vec![]),
            Judged::NotKnown(reason) => ("error", reason, vec![]),
        };
        out.checks.push(CheckResult {
            id: c.id,
            category: c.category,
            status,
            error,
            finding_count: found.len(),
        });
        out.findings.extend(found.into_iter().map(|f| Finding {
            id: f.id,
            check_id: c.id,
            category: c.category,
            severity: f.severity,
            title: f.title,
            description: f.description,
            evidence: f.evidence,
            remediation: f.remediation,
        }));
    }
    out
}

#[cfg(test)]
#[path = "lib_test.rs"]
mod tests;

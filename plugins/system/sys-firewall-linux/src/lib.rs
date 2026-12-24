// sys-firewall-linux — auto-detect active firewall backend, dump
// rules, normalise to the cross-OS FirewallRule shape.
//
// The kernel can hold rules of both nftables and iptables, so both are
// asked, and neither hides the other:
//   1. nft list ruleset       (everything but iptables-legacy)
//   2. iptables-save          (iptables-legacy, or a host without nft)
// iptables-nft keeps its rules in nftables, so nft lists them too. They
// are reported once, from nft: iptables-save leaves out what it does not
// know, and shows a native "from 10.0.0.1 only" as open to everybody.
//
// Without iptables-save and without nftables rules, the front ends:
//   3. ufw status numbered    (Debian/Ubuntu)
//   4. firewall-cmd --list-all (RHEL/SUSE/Fedora)
//
// The response names the backend: "nftables", "iptables",
// "nftables+iptables", "ufw" or "firewalld".

// The plugin entry points and host calls only exist on wasm32, so a
// native `cargo test` build sees everything they use as dead code.
// The wasm build still reports real dead code.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code, unused_imports))]

use extism_pdk::*;
use serde::{Deserialize, Serialize};

mod state;

#[cfg(target_arch = "wasm32")]
#[host_fn("platypus")]
extern "ExtismHost" {
    fn host_exec(req: String) -> Json<Envelope>;
}

#[derive(Deserialize, Default)]
struct Envelope {
    ok: bool,
    #[serde(default)]
    data: serde_json::Value,
    #[serde(default)]
    error: String,
}

#[derive(Serialize)]
struct ExecRequest {
    command: String,
    args: Vec<String>,
    #[serde(rename = "timeout_ms")]
    timeout_ms: u32,
}

#[derive(Deserialize, Default)]
struct ExecResponse {
    #[serde(default, rename = "exit_code")]
    exit_code: i32,
    #[serde(default)]
    stdout: String,
    #[serde(default)]
    stderr: String,
    #[serde(default)]
    stdout_truncated: bool,
}

// ---- request / response wire shapes ----

#[derive(Deserialize, Default)]
struct ListRequest {
    #[serde(default)]
    include_disabled: bool,
    #[serde(default)]
    filter: String,
    #[serde(default)]
    offset: u32,
    #[serde(default)]
    limit: u32,
}

#[derive(Serialize, Default)]
struct ListResponse {
    rules: Vec<FirewallRule>,
    backend: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    error: String,
    #[serde(rename = "totalCount", skip_serializing_if = "is_zero_u32")]
    total_count: u32,
    #[serde(rename = "hasMore", skip_serializing_if = "is_false")]
    has_more: bool,
}

fn is_zero_u32(n: &u32) -> bool {
    *n == 0
}
fn is_false(b: &bool) -> bool {
    !*b
}

const DEFAULT_LIMIT: u32 = 200;
const HARD_LIMIT: u32 = 5_000;

fn effective_limit(requested: u32) -> u32 {
    let n = if requested == 0 {
        DEFAULT_LIMIT
    } else {
        requested
    };
    n.min(HARD_LIMIT)
}

fn paginate<T>(items: Vec<T>, offset: u32, limit: u32) -> (Vec<T>, u32, bool) {
    let total = items.len() as u32;
    let off = (offset as usize).min(items.len());
    let lim = effective_limit(limit) as usize;
    let end = (off + lim).min(items.len());
    let slice: Vec<T> = items.into_iter().skip(off).take(end - off).collect();
    let has_more = (off + slice.len()) < total as usize;
    (slice, total, has_more)
}

#[derive(Serialize, Default, Debug, PartialEq)]
struct FirewallRule {
    #[serde(skip_serializing_if = "String::is_empty")]
    id: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    name: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    direction: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    action: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    protocol: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    src: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    dst: String,
    #[serde(rename = "srcPort", skip_serializing_if = "String::is_empty")]
    src_port: String,
    #[serde(rename = "dstPort", skip_serializing_if = "String::is_empty")]
    dst_port: String,
    enabled: bool,
    #[serde(rename = "interface", skip_serializing_if = "String::is_empty")]
    interface_: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    profile: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    raw: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    chain: String,
}

// ---- entry point ----

#[cfg(target_arch = "wasm32")]
#[plugin_fn]
pub fn list_firewall_rules(req: Json<ListRequest>) -> FnResult<String> {
    let r = req.0;
    let nft = try_nftables();
    let nft_ran = nft.is_some();
    let chosen: Option<(Vec<FirewallRule>, String)> = combine(nft, try_iptables())
        .or_else(try_ufw)
        .or_else(try_firewalld)
        // No rules at all is an answer too.
        .or_else(|| nft_ran.then(|| (Vec::new(), "nftables".to_string())));
    let (rules, backend) = match chosen {
        Some(v) => v,
        None => {
            return Ok(serde_json::to_string(&ListResponse {
                rules: Vec::new(),
                backend: String::new(),
                error: "no_supported_firewall_backend".to_string(),
                ..Default::default()
            })?)
        }
    };
    let filtered = filter_rules(rules, &r);
    let (sliced, total, has_more) = paginate(filtered, r.offset, r.limit);
    Ok(serde_json::to_string(&ListResponse {
        rules: sliced,
        backend,
        error: String::new(),
        total_count: total,
        has_more,
    })?)
}

#[derive(Serialize)]
struct StateResponse {
    families: Vec<state::Family>,
}

/// firewall_state sums up the same rules for the network security audit.
#[cfg(target_arch = "wasm32")]
#[plugin_fn]
pub fn firewall_state(_: ()) -> FnResult<String> {
    let nft = first_existing(&["/usr/sbin/nft", "/sbin/nft"])
        .map(|path| printed(&path, &["list".to_string(), "ruleset".to_string()]));
    let saved = |tools: &[&str]| {
        let path = first_existing(tools)?;
        // nft has the rules of iptables-nft as well.
        if matches!(nft, Some(Ok(_))) && uses_nftables(&path) {
            return None;
        }
        Some(printed(&path, &[]))
    };
    let v4 = saved(&["/sbin/iptables-save", "/usr/sbin/iptables-save"]);
    let v6 = saved(&["/sbin/ip6tables-save", "/usr/sbin/ip6tables-save"]);
    let families = state::families(&nft, &v4, &v6);
    Ok(serde_json::to_string(&StateResponse { families })?)
}

/// printed is the whole output of a command, or why there is none.
#[cfg(target_arch = "wasm32")]
fn printed(cmd: &str, args: &[String]) -> Result<String, String> {
    let out = run_one(cmd, args, 10_000).map_err(|e| format!("{cmd}: {e}"))?;
    if out.exit_code != 0 {
        let why = out.stderr.lines().next().unwrap_or("no message");
        return Err(format!("{cmd} ended with {}: {why}", out.exit_code));
    }
    if out.stdout_truncated {
        return Err(format!("{cmd}: more rules than can be read"));
    }
    Ok(out.stdout)
}

fn filter_rules(rules: Vec<FirewallRule>, r: &ListRequest) -> Vec<FirewallRule> {
    let needle = r.filter.to_ascii_lowercase();
    rules
        .into_iter()
        .filter(|rule| {
            if !r.include_disabled && !rule.enabled {
                return false;
            }
            if !needle.is_empty()
                && !rule.name.to_ascii_lowercase().contains(&needle)
                && !rule.raw.to_ascii_lowercase().contains(&needle)
            {
                return false;
            }
            true
        })
        .collect()
}

// ---- nftables and iptables together ----

#[derive(Default)]
struct Iptables {
    rules: Vec<FirewallRule>,
    // The rules are in nftables (iptables-nft), so nft lists them too.
    in_nftables: bool,
}

// combine joins what nft and iptables-save reported. None: neither has
// rules and iptables-save did not run, so a front end may know more.
fn combine(
    nft: Option<Vec<FirewallRule>>,
    iptables: Option<Iptables>,
) -> Option<(Vec<FirewallRule>, String)> {
    let asked_iptables = iptables.is_some();
    let mut ipt = iptables.unwrap_or_default();
    let mut rules = nft.unwrap_or_default();
    if ipt.in_nftables && !rules.is_empty() {
        ipt.rules.clear();
    }
    let backend = match (rules.is_empty(), ipt.rules.is_empty()) {
        (true, true) if !asked_iptables => return None,
        (true, _) => "iptables",
        (false, true) => "nftables",
        (false, false) => "nftables+iptables",
    };
    rules.extend(ipt.rules);
    Some((rules, backend.to_string()))
}

// ---- iptables backend ----

#[cfg(target_arch = "wasm32")]
fn try_iptables() -> Option<Iptables> {
    let path = first_existing(&["/sbin/iptables-save", "/usr/sbin/iptables-save"])?;
    let in_nftables = uses_nftables(&path);
    let resp = run_one(&path, &[], 10_000).ok()?;
    if resp.exit_code != 0 {
        return None;
    }
    let mut rules = parse_iptables_save(&resp.stdout);
    // Also try ip6tables-save and merge.
    if let Some(p6) = first_existing(&["/sbin/ip6tables-save", "/usr/sbin/ip6tables-save"]) {
        if let Ok(r6) = run_one(&p6, &[], 10_000) {
            if r6.exit_code == 0 {
                let mut v6_rules = parse_iptables_save(&r6.stdout);
                for r in v6_rules.iter_mut() {
                    if !r.id.is_empty() {
                        r.id = format!("v6:{}", r.id);
                    }
                }
                rules.append(&mut v6_rules);
            }
        }
    }
    Some(Iptables { rules, in_nftables })
}

// "iptables-save v1.8.11 (nf_tables)", or "(legacy)", or nothing before 1.8.
#[cfg(target_arch = "wasm32")]
fn uses_nftables(iptables_save: &str) -> bool {
    run_one(iptables_save, &["-V".to_string()], 10_000)
        .map(|r| r.stdout.contains("nf_tables"))
        .unwrap_or(false)
}

// parse_iptables_save handles the iptables-save output:
//   *filter
//   :INPUT ACCEPT [0:0]
//   :FORWARD DROP [0:0]
//   :OUTPUT ACCEPT [0:0]
//   -A INPUT -i lo -j ACCEPT
//   -A INPUT -p tcp --dport 22 -j ACCEPT
//   COMMIT
// The `-A <CHAIN> ...` lines are the rule rows. Other lines
// (`*table`, `:CHAIN POLICY`, `COMMIT`, `#`) are skipped.
fn parse_iptables_save(stdout: &str) -> Vec<FirewallRule> {
    let mut out = Vec::new();
    let mut current_table = String::from("filter");
    let mut chain_index: std::collections::HashMap<String, u32> = std::collections::HashMap::new();
    for line in stdout.lines() {
        let line = line.trim();
        if line.is_empty() || line.starts_with('#') || line == "COMMIT" {
            continue;
        }
        if let Some(t) = line.strip_prefix('*') {
            current_table = t.trim().to_string();
            continue;
        }
        if line.starts_with(':') {
            // Chain default-policy row; we don't surface those as
            // rules but could in a future revision.
            continue;
        }
        if let Some(rest) = line.strip_prefix("-A ") {
            let parts: Vec<&str> = rest.split_whitespace().collect();
            if parts.is_empty() {
                continue;
            }
            let chain = parts[0].to_string();
            let key = format!("{current_table}/{chain}");
            let idx = chain_index.entry(key.clone()).or_insert(0);
            *idx += 1;
            let id = format!("{current_table}:{chain}:{}", idx);
            let mut rule = FirewallRule {
                id,
                chain: format!("{current_table}/{chain}"),
                direction: chain_to_direction(&chain),
                enabled: true,
                raw: line.to_string(),
                ..Default::default()
            };
            apply_iptables_args(&mut rule, &parts[1..]);
            out.push(rule);
        }
    }
    out
}

// chain_to_direction maps the iptables built-in chain name to a
// crude direction. PREROUTING / FORWARD / POSTROUTING land as
// "both" because they cover NAT-style rewrites in either path.
fn chain_to_direction(chain: &str) -> String {
    match chain {
        "INPUT" => "in".to_string(),
        "OUTPUT" => "out".to_string(),
        "FORWARD" | "PREROUTING" | "POSTROUTING" => "both".to_string(),
        _ => String::new(),
    }
}

// apply_iptables_args walks the rest of an iptables -A row and
// fills in the FirewallRule fields. Handles the most common args:
// -p / --protocol, --dport / --sport, -s / -d, -i / -o, -j / --jump.
fn apply_iptables_args(rule: &mut FirewallRule, args: &[&str]) {
    let mut i = 0;
    while i < args.len() {
        let a = args[i];
        let next = || -> Option<&str> {
            if i + 1 < args.len() {
                Some(args[i + 1])
            } else {
                None
            }
        };
        match a {
            "-p" | "--protocol" => {
                if let Some(v) = next() {
                    rule.protocol = v.to_string();
                    i += 2;
                    continue;
                }
            }
            "--dport" | "--destination-port" => {
                if let Some(v) = next() {
                    rule.dst_port = v.to_string();
                    i += 2;
                    continue;
                }
            }
            "--sport" | "--source-port" => {
                if let Some(v) = next() {
                    rule.src_port = v.to_string();
                    i += 2;
                    continue;
                }
            }
            "-s" | "--source" => {
                if let Some(v) = next() {
                    rule.src = v.to_string();
                    i += 2;
                    continue;
                }
            }
            "-d" | "--destination" => {
                if let Some(v) = next() {
                    rule.dst = v.to_string();
                    i += 2;
                    continue;
                }
            }
            "-i" | "--in-interface" => {
                if let Some(v) = next() {
                    rule.interface_ = v.to_string();
                    i += 2;
                    continue;
                }
            }
            "-o" | "--out-interface" => {
                if let Some(v) = next() {
                    if rule.interface_.is_empty() {
                        rule.interface_ = v.to_string();
                    }
                    i += 2;
                    continue;
                }
            }
            "-j" | "--jump" => {
                if let Some(v) = next() {
                    rule.action = jump_to_action(v);
                    i += 2;
                    continue;
                }
            }
            _ => {}
        }
        i += 1;
    }
}

fn jump_to_action(jump: &str) -> String {
    match jump {
        "ACCEPT" => "allow".to_string(),
        "DROP" => "drop".to_string(),
        "REJECT" => "reject".to_string(),
        "LOG" => "log".to_string(),
        "MASQUERADE" => "masquerade".to_string(),
        "DNAT" | "SNAT" | "REDIRECT" => "nat".to_string(),
        other => other.to_lowercase(),
    }
}

// ---- nftables backend ----

#[cfg(target_arch = "wasm32")]
fn try_nftables() -> Option<Vec<FirewallRule>> {
    let path = first_existing(&["/usr/sbin/nft", "/sbin/nft"])?;
    let resp = run_one(&path, &["list".to_string(), "ruleset".to_string()], 10_000).ok()?;
    if resp.exit_code != 0 {
        return None;
    }
    Some(parse_nft_ruleset(&resp.stdout))
}

// parse_nft_ruleset walks the blocks of `nft list ruleset`: a line that
// ends in `{` opens one, a line `}` closes it. Each rule line of a chain
// becomes a FirewallRule with "<family> <table>/<chain>" in `chain` and
// the rule text in `raw`. Sets, maps and counters are blocks as well,
// without rules.
fn parse_nft_ruleset(stdout: &str) -> Vec<FirewallRule> {
    let mut out = Vec::new();
    let mut blocks: Vec<&str> = Vec::new();
    for line in stdout.lines() {
        let line = line.trim();
        if line.is_empty() || line.starts_with('#') {
            continue;
        }
        if line == "}" {
            blocks.pop();
            continue;
        }
        if let Some(opened) = line.strip_suffix('{') {
            blocks.push(opened.trim());
            continue;
        }
        let [table, chain] = blocks[..] else { continue };
        let (Some(table), Some(chain)) =
            (table.strip_prefix("table "), chain.strip_prefix("chain "))
        else {
            continue;
        };
        if !is_chain_header(line) {
            out.push(parse_nft_rule_line(line, table, chain));
        }
    }
    out
}

// is_chain_header: "type filter hook input priority filter; policy accept;"
// and the comment of a chain.
fn is_chain_header(line: &str) -> bool {
    line.starts_with("type ") || line.starts_with("policy ") || line.starts_with("comment ")
}

fn parse_nft_rule_line(line: &str, table: &str, chain: &str) -> FirewallRule {
    let mut rule = FirewallRule {
        chain: format!("{table}/{chain}"),
        direction: chain_to_direction(&chain.to_uppercase()),
        enabled: true,
        raw: line.to_string(),
        ..Default::default()
    };
    let tokens = nft_tokens(line);
    for (i, t) in tokens.iter().enumerate() {
        let value = || nft_value(&tokens[i + 1..]);
        match t.as_str() {
            "tcp" | "udp" | "icmp" | "icmpv6" if rule.protocol.is_empty() => {
                rule.protocol = t.clone()
            }
            "dport" => rule.dst_port = value(),
            "sport" => rule.src_port = value(),
            "saddr" => rule.src = value(),
            "daddr" => rule.dst = value(),
            "iifname" | "iif" => rule.interface_ = value(),
            "oifname" | "oif" if rule.interface_.is_empty() => rule.interface_ = value(),
            _ => {
                if let Some(action) = nft_action(t, tokens.get(i + 1)) {
                    rule.action = action;
                }
            }
        }
        // What follows is how it is rejected: "with icmp port-unreachable".
        if t == "reject" {
            break;
        }
    }
    rule
}

// nft_tokens splits at blanks, but keeps a "quoted text" and a { set } whole:
// a log prefix or a comment may well say "drop".
fn nft_tokens(line: &str) -> Vec<String> {
    let mut out = vec![String::new()];
    let (mut quoted, mut depth) = (false, 0u32);
    for c in line.chars() {
        match c {
            '"' => quoted = !quoted,
            '{' if !quoted => depth += 1,
            '}' if !quoted => depth = depth.saturating_sub(1),
            _ => {}
        }
        if c.is_whitespace() && !quoted && depth == 0 {
            out.push(String::new());
        } else if let Some(last) = out.last_mut() {
            last.push(c);
        }
    }
    out.retain(|t| !t.is_empty());
    out
}

// nft_value is what a match compares with: `22`, `!= 22`, `{ 80, 443 }`,
// `"lo"`. The keys of a map are not one value.
fn nft_value(after: &[String]) -> String {
    match after {
        [op, v, ..] if op == "!=" => format!("!= {}", v.trim_matches('"')),
        [v, ..] if v != "map" && v != "vmap" => v.trim_matches('"').to_string(),
        _ => String::new(),
    }
}

// nft_action names a statement the way jump_to_action names an iptables target.
fn nft_action(token: &str, next: Option<&String>) -> Option<String> {
    let action = match token {
        "accept" => "allow",
        "dnat" | "snat" | "redirect" => "nat",
        "drop" | "reject" | "log" | "masquerade" | "return" | "vmap" => token,
        "jump" | "goto" => return next.map(|chain| chain.to_lowercase()),
        _ => return None,
    };
    Some(action.to_string())
}

// ---- ufw backend ----

#[cfg(target_arch = "wasm32")]
fn try_ufw() -> Option<(Vec<FirewallRule>, String)> {
    let path = first_existing(&["/usr/sbin/ufw"])?;
    let resp = run_one(
        &path,
        &["status".to_string(), "numbered".to_string()],
        10_000,
    )
    .ok()?;
    if resp.exit_code != 0 {
        return None;
    }
    let rules = parse_ufw_status(&resp.stdout);
    if rules.is_empty() && !resp.stdout.contains("Status: active") {
        return None;
    }
    Some((rules, "ufw".to_string()))
}

// parse_ufw_status handles the `ufw status numbered` output:
//   Status: active
//   To                         Action      From
//   --                         ------      ----
//   [ 1] 22/tcp                ALLOW IN    Anywhere
//   [ 2] 80                    ALLOW IN    Anywhere (v6)
fn parse_ufw_status(stdout: &str) -> Vec<FirewallRule> {
    let mut out = Vec::new();
    for line in stdout.lines() {
        let trimmed = line.trim();
        if !trimmed.starts_with('[') {
            continue;
        }
        // Format: "[ N] <to-spec>  <ACTION DIR>  <from-spec>"
        let close = match trimmed.find(']') {
            Some(i) => i,
            None => continue,
        };
        let id = trimmed[1..close].trim().to_string();
        let rest = trimmed[close + 1..].trim();
        // Split into >=3 columns by 2+ spaces.
        let fields = split_double_space(rest);
        if fields.len() < 3 {
            continue;
        }
        let to = fields[0].clone();
        let action_dir = fields[1].clone();
        let from = fields[2].clone();
        let parts: Vec<&str> = action_dir.split_whitespace().collect();
        let action = parts.first().map(|s| s.to_lowercase()).unwrap_or_default();
        let direction = parts
            .get(1)
            .map(|s| match *s {
                "IN" => "in".to_string(),
                "OUT" => "out".to_string(),
                _ => String::new(),
            })
            .unwrap_or_default();
        // Best-effort: "22/tcp" → port=22, proto=tcp.
        let (dst_port, protocol) = split_port_proto(&to);
        out.push(FirewallRule {
            id: format!("ufw:{id}"),
            direction,
            action: match action.as_str() {
                "allow" => "allow".to_string(),
                "deny" => "deny".to_string(),
                "reject" => "reject".to_string(),
                "limit" => "allow".to_string(), // limit is rate-limited allow
                other => other.to_string(),
            },
            protocol,
            src: from,
            dst_port,
            enabled: true,
            raw: trimmed.to_string(),
            ..Default::default()
        });
    }
    out
}

// split_double_space splits on runs of >=2 spaces — preserves
// internal single spaces in field values (e.g. "Anywhere (v6)").
fn split_double_space(s: &str) -> Vec<String> {
    let mut out = Vec::new();
    let mut cur = String::new();
    let mut spaces = 0usize;
    for ch in s.chars() {
        if ch == ' ' {
            spaces += 1;
            if spaces >= 2 && !cur.is_empty() {
                out.push(cur.trim().to_string());
                cur.clear();
            }
        } else {
            if spaces > 0 && !cur.is_empty() && spaces < 2 {
                cur.push(' ');
            }
            spaces = 0;
            cur.push(ch);
        }
    }
    if !cur.is_empty() {
        out.push(cur.trim().to_string());
    }
    out
}

fn split_port_proto(to: &str) -> (String, String) {
    if let Some(idx) = to.find('/') {
        return (to[..idx].to_string(), to[idx + 1..].to_string());
    }
    (to.to_string(), String::new())
}

// ---- firewalld backend (very thin v1 — surface raw rich rules) ----

#[cfg(target_arch = "wasm32")]
fn try_firewalld() -> Option<(Vec<FirewallRule>, String)> {
    let path = first_existing(&["/usr/bin/firewall-cmd"])?;
    let resp = run_one(&path, &["--list-all".to_string()], 10_000).ok()?;
    if resp.exit_code != 0 {
        return None;
    }
    let rules = parse_firewalld_list_all(&resp.stdout);
    Some((rules, "firewalld".to_string()))
}

// parse_firewalld_list_all skims `firewall-cmd --list-all` output.
// We surface the active services + ports as rules with raw=<line>;
// rich rules ("rich rules: ...") become individual rule rows.
fn parse_firewalld_list_all(stdout: &str) -> Vec<FirewallRule> {
    let mut out = Vec::new();
    let mut zone = String::new();
    for line in stdout.lines() {
        let trimmed = line.trim();
        if trimmed.is_empty() {
            continue;
        }
        // Zone line: "public (active)"
        if let Some(rest) = trimmed.strip_suffix("(active)") {
            zone = rest.trim().to_string();
            continue;
        }
        if let Some(rest) = trimmed.strip_prefix("services: ") {
            for s in rest.split_whitespace() {
                out.push(FirewallRule {
                    id: format!("firewalld:{zone}:service:{s}"),
                    name: s.to_string(),
                    chain: zone.clone(),
                    direction: "in".to_string(),
                    action: "allow".to_string(),
                    enabled: true,
                    raw: format!("services: {s}"),
                    ..Default::default()
                });
            }
            continue;
        }
        if let Some(rest) = trimmed.strip_prefix("ports: ") {
            for p in rest.split_whitespace() {
                let (port, proto) = split_port_proto(p);
                out.push(FirewallRule {
                    id: format!("firewalld:{zone}:port:{p}"),
                    chain: zone.clone(),
                    direction: "in".to_string(),
                    action: "allow".to_string(),
                    protocol: proto,
                    dst_port: port,
                    enabled: true,
                    raw: format!("ports: {p}"),
                    ..Default::default()
                });
            }
            continue;
        }
        if let Some(rest) = trimmed.strip_prefix("rich rules: ") {
            for r in rest.split('\n') {
                let r = r.trim();
                if r.is_empty() {
                    continue;
                }
                out.push(FirewallRule {
                    id: format!("firewalld:{zone}:rich"),
                    chain: zone.clone(),
                    enabled: true,
                    raw: r.to_string(),
                    ..Default::default()
                });
            }
        }
    }
    out
}

// ---- exec helper ----

#[cfg(target_arch = "wasm32")]
fn first_existing(candidates: &[&str]) -> Option<String> {
    for c in candidates {
        if probe_exists(c) {
            return Some((*c).to_string());
        }
    }
    None
}

#[cfg(target_arch = "wasm32")]
fn probe_exists(path: &str) -> bool {
    let req = ExecRequest {
        command: "/bin/sh".to_string(),
        args: vec![
            "-c".to_string(),
            format!("command -v {path} >/dev/null 2>&1"),
        ],
        timeout_ms: 2_000,
    };
    let body = match serde_json::to_string(&req) {
        Ok(s) => s,
        Err(_) => return false,
    };
    let env: Envelope = match unsafe { host_exec(body) } {
        Ok(j) => j.0,
        Err(_) => return false,
    };
    if !env.ok {
        return false;
    }
    let resp: ExecResponse = match serde_json::from_value(env.data) {
        Ok(r) => r,
        Err(_) => return false,
    };
    resp.exit_code == 0
}

#[cfg(target_arch = "wasm32")]
fn run_one(cmd: &str, args: &[String], timeout_ms: u32) -> Result<ExecResponse, String> {
    let req = ExecRequest {
        command: cmd.to_string(),
        args: args.to_vec(),
        timeout_ms,
    };
    let body = serde_json::to_string(&req).map_err(|e| format!("encode_exec_req: {e}"))?;
    let env: Envelope = unsafe { host_exec(body).map_err(|e| format!("host_exec: {e}"))?.0 };
    if !env.ok {
        return Err(env.error);
    }
    serde_json::from_value(env.data).map_err(|e| format!("decode_exec_resp: {e}"))
}

// ============================================================
// Pure-function unit tests
// ============================================================
#[cfg(test)]
mod tests {
    use super::*;

    // ---- parse_iptables_save ----

    #[test]
    fn parse_iptables_basic() {
        let stdout = "\
*filter
:INPUT ACCEPT [0:0]
:FORWARD DROP [0:0]
:OUTPUT ACCEPT [0:0]
-A INPUT -i lo -j ACCEPT
-A INPUT -p tcp --dport 22 -j ACCEPT
-A INPUT -j DROP
COMMIT
";
        let rules = parse_iptables_save(stdout);
        assert_eq!(rules.len(), 3);
        assert_eq!(rules[0].chain, "filter/INPUT");
        assert_eq!(rules[0].direction, "in");
        assert_eq!(rules[0].interface_, "lo");
        assert_eq!(rules[0].action, "allow");

        assert_eq!(rules[1].protocol, "tcp");
        assert_eq!(rules[1].dst_port, "22");
        assert_eq!(rules[1].action, "allow");

        assert_eq!(rules[2].action, "drop");
    }

    #[test]
    fn parse_iptables_multiple_tables() {
        let stdout = "\
*nat
-A POSTROUTING -o eth0 -j MASQUERADE
COMMIT
*filter
-A INPUT -p tcp --dport 80 -j ACCEPT
COMMIT
";
        let rules = parse_iptables_save(stdout);
        assert_eq!(rules.len(), 2);
        assert_eq!(rules[0].chain, "nat/POSTROUTING");
        assert_eq!(rules[0].action, "masquerade");
        assert_eq!(rules[1].chain, "filter/INPUT");
    }

    #[test]
    fn parse_iptables_skips_chain_decls_and_comments() {
        let stdout = "\
# Generated by iptables-save
*filter
:INPUT ACCEPT [0:0]
COMMIT
";
        assert!(parse_iptables_save(stdout).is_empty());
    }

    // ---- chain_to_direction ----

    #[test]
    fn chain_direction_mapping() {
        assert_eq!(chain_to_direction("INPUT"), "in");
        assert_eq!(chain_to_direction("OUTPUT"), "out");
        assert_eq!(chain_to_direction("FORWARD"), "both");
        assert_eq!(chain_to_direction("PREROUTING"), "both");
        assert_eq!(chain_to_direction("USER_DEFINED"), "");
    }

    // ---- jump_to_action ----

    #[test]
    fn jump_action_mapping() {
        assert_eq!(jump_to_action("ACCEPT"), "allow");
        assert_eq!(jump_to_action("DROP"), "drop");
        assert_eq!(jump_to_action("REJECT"), "reject");
        assert_eq!(jump_to_action("MASQUERADE"), "masquerade");
        assert_eq!(jump_to_action("CUSTOM_CHAIN"), "custom_chain");
    }

    // ---- parse_nft_ruleset ----

    #[test]
    fn parse_nft_basic() {
        let stdout = "\
table inet filter {
    chain input {
        type filter hook input priority 0; policy accept;
        iifname \"lo\" accept
        tcp dport 22 accept
        tcp dport 80 accept
    }
    chain forward {
        type filter hook forward priority 0; policy drop;
    }
}
";
        let rules = parse_nft_ruleset(stdout);
        // 3 rules in input chain, 0 in forward.
        assert_eq!(rules.len(), 3);
        assert_eq!(rules[0].interface_, "lo");
        assert_eq!(rules[0].action, "allow");
        assert_eq!(rules[0].chain, "inet filter/input");
        assert_eq!(rules[1].dst_port, "22");
        assert_eq!(rules[1].protocol, "tcp");
    }

    // `nft list ruleset` on Debian 13 with native rules and iptables-nft.
    const NFT_BOTH: &str = "\
table inet f {
	set s {
		type ipv4_addr
		elements = { 1.2.3.4,
			     5.6.7.8 }
	}

	chain input {
		type filter hook input priority filter; policy accept;
		tcp dport 22 counter packets 0 bytes 0 accept
		ip saddr @s tcp dport { 80, 443 } drop
	}
}
table ip filter {
	chain INPUT {
		type filter hook input priority filter; policy accept;
		tcp dport 8080 counter packets 0 bytes 0 drop
	}

	chain DOCKER {
	}

	chain FORWARD {
		type filter hook forward priority filter; policy accept;
		counter packets 0 bytes 0 jump DOCKER
	}
}
";
    // What iptables-save says on the same host.
    const SAVE_BOTH: &str = "\
# Generated by iptables-nft-save v1.8.11 (nf_tables) on Tue Dec 22 10:51:07 2026
*filter
:INPUT ACCEPT [0:0]
:FORWARD ACCEPT [0:0]
:OUTPUT ACCEPT [0:0]
:DOCKER - [0:0]
-A INPUT -p tcp -m tcp --dport 8080 -m comment --comment web -j DROP
-A FORWARD -j DOCKER
COMMIT
";

    #[test]
    fn parse_nft_keeps_the_table_after_a_set() {
        let rules = parse_nft_ruleset(NFT_BOTH);
        assert_eq!(rules[0].chain, "inet f/input");
        assert_eq!(rules[1].src, "@s");
        assert_eq!(rules[1].dst_port, "{ 80, 443 }");
        assert_eq!(rules[1].action, "drop");
    }

    #[test]
    fn parse_nft_keeps_a_rule_that_starts_with_a_counter() {
        let rules = parse_nft_ruleset(NFT_BOTH);
        assert_eq!(rules.len(), 4);
        assert_eq!(rules[3].chain, "ip filter/FORWARD");
        assert_eq!(rules[3].action, "docker");
    }

    #[test]
    fn parse_nft_statements() {
        let of = |line: &str| parse_nft_rule_line(line, "inet t", "c");
        assert_eq!(of("oifname \"eth0\" masquerade").action, "masquerade");
        assert_eq!(of("oifname \"eth0\" masquerade").interface_, "eth0");
        assert_eq!(of("tcp dport 80 dnat to 10.1.1.1:81").action, "nat");
        assert_eq!(of("iifname != \"lo\" drop").interface_, "!= lo");
        // Neither a text nor the kind of a reject is part of the match.
        assert_eq!(
            of("log prefix \"will drop udp \" accept comment \"no drop\"").action,
            "allow"
        );
        assert_eq!(of("log prefix \"will drop udp \"").action, "log");
        let reject = of("ip saddr 10.0.0.1 reject with icmp port-unreachable");
        assert_eq!(
            (reject.action.as_str(), reject.protocol.as_str()),
            ("reject", "")
        );
        let map = of("tcp dport vmap { 22 : accept, 23 : drop }");
        assert_eq!((map.action.as_str(), map.dst_port.as_str()), ("vmap", ""));
    }

    // ---- combine ----

    fn iptables(in_nftables: bool) -> Option<Iptables> {
        Some(Iptables {
            rules: parse_iptables_save(SAVE_BOTH),
            in_nftables,
        })
    }

    #[test]
    fn iptables_nft_neither_hides_nor_repeats_rules() {
        let nft = parse_nft_ruleset(NFT_BOTH);
        let (rules, backend) = combine(Some(nft.clone()), iptables(true)).unwrap();
        assert_eq!(backend, "nftables");
        assert_eq!(rules, nft);
    }

    #[test]
    fn iptables_legacy_rules_are_added_to_nftables() {
        let (rules, backend) = combine(Some(parse_nft_ruleset(NFT_BOTH)), iptables(false)).unwrap();
        assert_eq!(backend, "nftables+iptables");
        assert_eq!(rules.len(), 6);
        assert_eq!(rules[0].chain, "inet f/input");
        assert_eq!(rules[5].raw, "-A FORWARD -j DOCKER");
    }

    #[test]
    fn one_backend_alone_and_none() {
        let nft = || Some(parse_nft_ruleset(NFT_BOTH));
        assert_eq!(combine(nft(), None).unwrap().1, "nftables");
        assert_eq!(
            combine(nft(), Some(Iptables::default())).unwrap().1,
            "nftables"
        );
        assert_eq!(combine(None, iptables(true)).unwrap().1, "iptables");
        assert_eq!(
            combine(Some(vec![]), Some(Iptables::default())).unwrap().1,
            "iptables"
        );
        // Nothing found: ufw and firewalld are asked.
        assert!(combine(Some(vec![]), None).is_none());
        assert!(combine(None, None).is_none());
    }

    // ---- parse_ufw_status ----

    #[test]
    fn parse_ufw_basic() {
        let stdout = "\
Status: active

     To                         Action      From
     --                         ------      ----
[ 1] 22/tcp                     ALLOW IN    Anywhere
[ 2] 80                         ALLOW IN    Anywhere (v6)
[ 3] 443/tcp                    DENY IN     192.168.1.0/24
";
        let rules = parse_ufw_status(stdout);
        assert_eq!(rules.len(), 3);
        assert_eq!(rules[0].id, "ufw:1");
        assert_eq!(rules[0].action, "allow");
        assert_eq!(rules[0].direction, "in");
        assert_eq!(rules[0].protocol, "tcp");
        assert_eq!(rules[0].dst_port, "22");

        assert_eq!(rules[2].action, "deny");
        assert_eq!(rules[2].src, "192.168.1.0/24");
        assert_eq!(rules[2].dst_port, "443");
    }

    // ---- split_port_proto ----

    #[test]
    fn split_port_proto_with_slash() {
        assert_eq!(
            split_port_proto("22/tcp"),
            ("22".to_string(), "tcp".to_string())
        );
        assert_eq!(
            split_port_proto("8080/udp"),
            ("8080".to_string(), "udp".to_string())
        );
    }

    #[test]
    fn split_port_proto_without_slash() {
        assert_eq!(split_port_proto("80"), ("80".to_string(), String::new()));
    }

    // ---- filter_rules ----

    #[test]
    fn filter_includes_disabled_when_requested() {
        let rules = vec![
            FirewallRule {
                name: "A".to_string(),
                enabled: true,
                ..Default::default()
            },
            FirewallRule {
                name: "B".to_string(),
                enabled: false,
                ..Default::default()
            },
        ];
        let req = ListRequest {
            include_disabled: true,
            filter: String::new(),
            offset: 0,
            limit: 0,
        };
        assert_eq!(filter_rules(rules.clone(), &req).len(), 2);
        let req = ListRequest::default();
        assert_eq!(filter_rules(rules, &req).len(), 1);
    }

    #[test]
    fn filter_by_substring_matches_name_or_raw() {
        let rules = vec![
            FirewallRule {
                name: "Docker".to_string(),
                enabled: true,
                ..Default::default()
            },
            FirewallRule {
                raw: "DOCKER-USER stuff".to_string(),
                enabled: true,
                ..Default::default()
            },
            FirewallRule {
                name: "Skype".to_string(),
                enabled: true,
                ..Default::default()
            },
        ];
        let req = ListRequest {
            filter: "docker".to_string(),
            include_disabled: false,
            offset: 0,
            limit: 0,
        };
        let out = filter_rules(rules, &req);
        assert_eq!(out.len(), 2);
    }
}

// Make FirewallRule cloneable in tests (the prod code never clones
// it). Cheap to add since all fields are owned strings + bools.
#[cfg(test)]
impl Clone for FirewallRule {
    fn clone(&self) -> Self {
        FirewallRule {
            id: self.id.clone(),
            name: self.name.clone(),
            direction: self.direction.clone(),
            action: self.action.clone(),
            protocol: self.protocol.clone(),
            src: self.src.clone(),
            dst: self.dst.clone(),
            src_port: self.src_port.clone(),
            dst_port: self.dst_port.clone(),
            enabled: self.enabled,
            interface_: self.interface_.clone(),
            profile: self.profile.clone(),
            raw: self.raw.clone(),
            chain: self.chain.clone(),
        }
    }
}

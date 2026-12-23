// rules.rs — credential-pattern rule pack for sys-config-audit v3.
//
// Mirrors the ~50-rule subset of the gitleaks ruleset that's both
// (a) high-signal in production and (b) substring-or-regex
// expressible without backreferences / lookaheads. The legacy
// agent-side detector wrapped gitleaks v8 directly; we can't ship a
// full Go gitleaks binary into wasm32, so this is a hand-curated
// re-implementation. Future versions can grow the table.
//
// Each rule has:
//   - id:          stable identifier used for the leak's `id` field
//                  (auditor.gitleaks.<id>) and the `pattern` field
//                  (rule.id raw, no prefix).
//   - regex:       compiled lazily on first use; ASCII-only so we
//                  don't pull in the unicode tables.
//   - risk:        "high" (cloud / private-key class), "medium"
//                  (generic credential indicators), "low" (low-
//                  signal heuristics — currently unused, kept for
//                  future entries).
//   - title:       human-readable line shown in the UI's row title.
//
// The matcher returns the first match per line so a long noisy line
// with many AKIA-shaped tokens still produces only one AWS finding.
//
// What was matched never leaves this file in clear: a match becomes the
// text a finding shows (Rule::evidence) here. A pattern with a group
// `keep` shows that group and nothing else.

use regex::{Captures, Regex};
use std::sync::OnceLock;

#[derive(Debug)]
pub struct Rule {
    pub id: &'static str,
    pub pattern: &'static str,
    pub risk: &'static str,
    pub title: &'static str,
}

/// MASK stands for a secret in what a finding shows.
pub const MASK: &str = "****";

impl Rule {
    /// evidence is what a finding may show of a match.
    fn evidence(&self, m: &Captures) -> String {
        match m.name("keep") {
            Some(keep) => format!("{}{MASK}", keep.as_str()),
            None => redact(&m[0]),
        }
    }
}

// redact returns first 4 + last 4 chars with **** between them, for the
// long tokens the rules without a `keep` group match. <=8 chars get
// replaced wholesale with stars.
fn redact(s: &str) -> String {
    let chars: Vec<char> = s.chars().collect();
    if chars.len() <= 8 {
        return "*".repeat(chars.len());
    }
    let head: String = chars[..4].iter().collect();
    let tail: String = chars[chars.len() - 4..].iter().collect();
    format!("{head}{MASK}{tail}")
}

// assignment is the pattern of a value given to a name that ends in $name:
// NAME=value, "name": "value", 'name' => 'value' or define('NAME', 'value').
// is_secret decides about the value.
macro_rules! assignment {
    ($name:literal) => {
        concat!(
            r#"(?P<keep>(?i-u:\b(?:"#,
            $name,
            r#"))(?:\\?["']?\s*(?:=>|[:=])|["']\s*,)\s*)"#,
            r#"(?:\\?"(?P<double>[^"]*?)\\?"|'(?P<single>[^']*)'|(?P<bare>[^\s"'\\;,&|]+))"#
        )
    };
}

pub const GENERIC_PASSWORD: &str = "generic-password";

// RULES is the ordered list. Earlier entries take precedence on a
// line — a Stripe key matches "stripe-live-key" rather than the
// fallback "generic-api-key" because it appears first.
pub const RULES: &[Rule] = &[
    // ---- cloud providers (high-risk) ---------------------------
    Rule {
        id: "aws-access-token",
        pattern: r"\b(AKIA|ASIA|AGPA|AIDA|AROA|AIPA|ANPA|ANVA|ASCA)[0-9A-Z]{16}\b",
        risk: "high",
        title: "AWS access key id",
    },
    Rule {
        // Heuristic: AWS access keys often appear next to a 40-char
        // base64-ish secret. Match the phrase "aws_secret" (or
        // similar) followed by an = and a 40-char token.
        id: "aws-secret-access-key",
        pattern: r#"(?i-u)aws[_\-\.]?(secret[_\-\.]?access[_\-\.]?key|secret)[\"']?\s*[:=]\s*[\"']?([A-Za-z0-9/+=]{40})[\"']?"#,
        risk: "high",
        title: "AWS secret access key",
    },
    Rule {
        id: "gcp-api-key",
        pattern: r"\bAIza[0-9A-Za-z\-_]{35}\b",
        risk: "high",
        title: "Google Cloud API key",
    },
    Rule {
        id: "gcp-service-account",
        pattern: r#""type"\s*:\s*"service_account""#,
        risk: "high",
        title: "GCP service account JSON key",
    },
    Rule {
        // Azure SAS tokens carry sig= + se= + sp= triples.
        id: "azure-sas-token",
        pattern: r"\bsig=[A-Za-z0-9%]{32,}&se=[0-9TZ\-\:]+&sp=[a-z]+\b",
        risk: "high",
        title: "Azure shared-access-signature token",
    },
    Rule {
        id: "azure-storage-account-key",
        pattern: r#"(?i-u)account[_\-]?key[\"']?\s*[:=]\s*[\"']?([A-Za-z0-9+/=]{86}==)"#,
        risk: "high",
        title: "Azure storage account key",
    },

    // ---- payment processors (high-risk) ------------------------
    Rule {
        id: "stripe-live-key",
        pattern: r"\bsk_live_[0-9A-Za-z]{24,}\b",
        risk: "high",
        title: "Stripe live secret key",
    },
    Rule {
        id: "stripe-restricted-key",
        pattern: r"\brk_live_[0-9A-Za-z]{24,}\b",
        risk: "high",
        title: "Stripe restricted live key",
    },
    Rule {
        id: "stripe-test-key",
        pattern: r"\bsk_test_[0-9A-Za-z]{24,}\b",
        risk: "medium",
        title: "Stripe test secret key",
    },
    Rule {
        id: "square-access-token",
        pattern: r"\bsq0atp-[0-9A-Za-z\-_]{22}\b",
        risk: "high",
        title: "Square access token",
    },
    Rule {
        id: "shopify-access-token",
        pattern: r"\bshpat_[0-9a-fA-F]{32}\b",
        risk: "high",
        title: "Shopify private app access token",
    },

    // ---- VCS / dev platforms (high-risk) -----------------------
    Rule {
        id: "github-pat",
        pattern: r"\bghp_[0-9A-Za-z]{36,}\b",
        risk: "high",
        title: "GitHub personal-access-token",
    },
    Rule {
        id: "github-oauth",
        pattern: r"\bgho_[0-9A-Za-z]{36,}\b",
        risk: "high",
        title: "GitHub OAuth access token",
    },
    Rule {
        id: "github-server",
        pattern: r"\bghs_[0-9A-Za-z]{36,}\b",
        risk: "high",
        title: "GitHub App installation token",
    },
    Rule {
        id: "github-user",
        pattern: r"\bghu_[0-9A-Za-z]{36,}\b",
        risk: "high",
        title: "GitHub App user token",
    },
    Rule {
        id: "github-refresh",
        pattern: r"\bghr_[0-9A-Za-z]{36,}\b",
        risk: "high",
        title: "GitHub refresh token",
    },
    Rule {
        id: "github-fine-grained",
        pattern: r"\bgithub_pat_[0-9A-Za-z_]{82,}\b",
        risk: "high",
        title: "GitHub fine-grained PAT",
    },
    Rule {
        id: "gitlab-pat",
        pattern: r"\bglpat-[0-9A-Za-z\-_]{20}\b",
        risk: "high",
        title: "GitLab personal-access-token",
    },

    // ---- chat / collaboration (high-risk) ----------------------
    Rule {
        id: "slack-bot-token",
        pattern: r"\bxoxb-[0-9]{10,}-[0-9]{10,}-[0-9A-Za-z]{20,}\b",
        risk: "high",
        title: "Slack bot token",
    },
    Rule {
        id: "slack-user-token",
        pattern: r"\bxoxp-[0-9]{10,}-[0-9]{10,}-[0-9]{10,}-[0-9A-Za-z]{20,}\b",
        risk: "high",
        title: "Slack user token",
    },
    Rule {
        id: "slack-app-token",
        pattern: r"(?i-u)\bxapp-\d-[A-Z0-9]+-\d+-[a-z0-9]+\b",
        risk: "high",
        title: "Slack app-level token",
    },
    Rule {
        id: "slack-legacy-workspace-token",
        pattern: r"\bxoxa-[0-9A-Za-z\-]{20,}\b",
        risk: "high",
        title: "Slack legacy workspace token",
    },
    Rule {
        id: "slack-webhook",
        pattern: r"https://hooks\.slack\.com/services/T[A-Z0-9]+/B[A-Z0-9]+/[0-9A-Za-z]{20,}",
        risk: "medium",
        title: "Slack incoming webhook URL",
    },
    Rule {
        id: "discord-bot-token",
        pattern: r"\b[MNO][A-Za-z0-9_\-]{23,28}\.[A-Za-z0-9_\-]{6,7}\.[A-Za-z0-9_\-]{27,38}\b",
        risk: "high",
        title: "Discord bot token",
    },
    Rule {
        id: "discord-webhook",
        pattern: r"https://discord(?:app)?\.com/api/webhooks/[0-9]+/[A-Za-z0-9_\-]+",
        risk: "medium",
        title: "Discord webhook URL",
    },
    Rule {
        id: "telegram-bot-token",
        pattern: r"\b[0-9]{8,10}:[A-Za-z0-9_\-]{35}\b",
        risk: "high",
        title: "Telegram bot token",
    },

    // ---- comms providers (high-risk) ---------------------------
    Rule {
        id: "twilio-api-key",
        pattern: r"\bSK[0-9a-fA-F]{32}\b",
        risk: "high",
        title: "Twilio API key",
    },
    Rule {
        id: "twilio-account-sid",
        pattern: r"\bAC[0-9a-fA-F]{32}\b",
        risk: "medium",
        title: "Twilio account SID",
    },
    Rule {
        id: "sendgrid-api-key",
        pattern: r"\bSG\.[A-Za-z0-9_\-]{22}\.[A-Za-z0-9_\-]{43}\b",
        risk: "high",
        title: "SendGrid API key",
    },
    Rule {
        id: "mailgun-api-key",
        pattern: r"\bkey-[0-9a-zA-Z]{32}\b",
        risk: "high",
        title: "Mailgun API key",
    },
    Rule {
        id: "mailchimp-api-key",
        pattern: r"\b[0-9a-f]{32}-us[0-9]{1,2}\b",
        risk: "high",
        title: "Mailchimp API key",
    },
    Rule {
        id: "postmark-server-token",
        pattern: r#"(?i-u)x-postmark-server-token[\"']?\s*[:=]\s*[\"']?([0-9a-f\-]{36})"#,
        risk: "high",
        title: "Postmark server token",
    },

    // ---- LLM / AI providers (high-risk) ------------------------
    Rule {
        id: "openai-api-key",
        pattern: r"\bsk-[A-Za-z0-9_\-]{20,}T3BlbkFJ[A-Za-z0-9_\-]{20,}\b",
        risk: "high",
        title: "OpenAI API key",
    },
    Rule {
        id: "anthropic-api-key",
        pattern: r"\bsk-ant-[A-Za-z0-9_\-]{40,}\b",
        risk: "high",
        title: "Anthropic API key",
    },

    // ---- package registries (high-risk) ------------------------
    Rule {
        id: "npm-token",
        pattern: r"\bnpm_[A-Za-z0-9]{36,}\b",
        risk: "high",
        title: "npm access token",
    },
    Rule {
        id: "pypi-upload-token",
        pattern: r"\bpypi-AgEIcHlwaS5vcmc[A-Za-z0-9_\-]{50,}\b",
        risk: "high",
        title: "PyPI upload token",
    },
    Rule {
        id: "docker-hub-pat",
        pattern: r"\bdckr_pat_[A-Za-z0-9_\-]{20,}\b",
        risk: "high",
        title: "Docker Hub personal-access-token",
    },

    // ---- infra / monitoring (high-risk) ------------------------
    Rule {
        id: "digitalocean-pat",
        pattern: r"\bdop_v1_[a-f0-9]{64}\b",
        risk: "high",
        title: "DigitalOcean personal-access-token",
    },
    Rule {
        id: "cloudflare-api-token",
        pattern: r#"(?i-u)cf[_\-]?(api[_\-]?)?token[\"']?\s*[:=]\s*[\"']?([A-Za-z0-9_\-]{40})"#,
        risk: "high",
        title: "Cloudflare API token",
    },
    Rule {
        id: "heroku-api-key",
        pattern: r#"(?i-u)heroku[_\-]?(api[_\-]?)?key[\"']?\s*[:=]\s*[\"']?([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})"#,
        risk: "high",
        title: "Heroku API key",
    },
    Rule {
        id: "datadog-api-key",
        pattern: r#"(?i-u)dd[_\-]?(api[_\-]?)?key[\"']?\s*[:=]\s*[\"']?([a-f0-9]{32})"#,
        risk: "high",
        title: "Datadog API key",
    },
    Rule {
        id: "newrelic-license-key",
        pattern: r"\b[a-f0-9]{40}NRAL\b",
        risk: "high",
        title: "New Relic license key",
    },
    Rule {
        id: "sentry-dsn",
        pattern: r"https://[0-9a-f]{32}@[a-zA-Z0-9.-]+sentry\.io/[0-9]+",
        risk: "medium",
        title: "Sentry DSN with embedded credential",
    },
    Rule {
        id: "pagerduty-api-key",
        pattern: r#"(?i-u)pagerduty[_\-]?(api[_\-]?)?key[\"']?\s*[:=]\s*[\"']?([0-9A-Za-z\-_+]{20,})"#,
        risk: "high",
        title: "PagerDuty API key",
    },
    Rule {
        id: "circleci-token",
        pattern: r"\bCCIPAT_[A-Za-z0-9]{40}\b",
        risk: "high",
        title: "CircleCI personal-access-token",
    },

    // ---- secret managers / identity (high-risk) ----------------
    Rule {
        id: "vault-token",
        pattern: r"\bhvs\.[A-Za-z0-9_\-]{24,}\b",
        risk: "high",
        title: "HashiCorp Vault service token",
    },
    Rule {
        id: "okta-api-token",
        pattern: r"\b00[A-Za-z0-9_\-]{40}\b",
        risk: "high",
        title: "Okta API token (heuristic)",
    },
    Rule {
        id: "auth0-client-secret",
        pattern: r#"(?i-u)auth0[_\-]?client[_\-]?secret[\"']?\s*[:=]\s*[\"']?([A-Za-z0-9_\-]{40,})"#,
        risk: "high",
        title: "Auth0 client secret",
    },

    // ---- private keys (high-risk) ------------------------------
    Rule {
        id: "private-key-rsa",
        pattern: r"-----BEGIN RSA PRIVATE KEY-----",
        risk: "high",
        title: "RSA private key block",
    },
    Rule {
        id: "private-key-openssh",
        pattern: r"-----BEGIN OPENSSH PRIVATE KEY-----",
        risk: "high",
        title: "OpenSSH private key block",
    },
    Rule {
        id: "private-key-encrypted",
        pattern: r"-----BEGIN ENCRYPTED PRIVATE KEY-----",
        risk: "medium",
        title: "Encrypted private key block",
    },
    Rule {
        id: "private-key-ec",
        pattern: r"-----BEGIN EC PRIVATE KEY-----",
        risk: "high",
        title: "EC private key block",
    },
    Rule {
        id: "private-key-dsa",
        pattern: r"-----BEGIN DSA PRIVATE KEY-----",
        risk: "high",
        title: "DSA private key block",
    },
    Rule {
        id: "private-key-pgp",
        pattern: r"-----BEGIN PGP PRIVATE KEY BLOCK-----",
        risk: "high",
        title: "PGP private key block",
    },

    // ---- generic / heuristic (medium-risk) ---------------------
    Rule {
        // JWT three-segment shape with "alg" header.
        id: "jwt",
        pattern: r"\beyJ[A-Za-z0-9_\-]{6,}\.eyJ[A-Za-z0-9_\-]{10,}\.[A-Za-z0-9_\-]{10,}\b",
        risk: "high",
        title: "JSON Web Token",
    },
    Rule {
        id: "bearer-token",
        pattern: r"(?i-u)\bBearer\s+[A-Za-z0-9_\-\.=:/+]{20,}\b",
        risk: "medium",
        title: "Authorization Bearer header",
    },
    Rule {
        // Any scheme: databases and brokers are configured with such URLs.
        id: "basic-auth-url",
        pattern: r#"(?P<keep>\b[A-Za-z][A-Za-z0-9+.\-]{1,31}://)[^\s:@/]*:(?P<bare>[^\s/"'<>]+)@[A-Za-z0-9\.\-]+"#,
        risk: "medium",
        title: "URL with embedded basic-auth credentials",
    },
    Rule {
        id: "generic-api-key",
        pattern: assignment!(r"[A-Z0-9_.\-]{0,64}api[_\-]?key"),
        risk: "medium",
        title: "Generic API key assignment",
    },
    Rule {
        id: "generic-secret",
        pattern: assignment!(
            r"[A-Z0-9_.\-]{0,64}(?:secret(?:[_\-]?key(?:[_\-]?base)?)?|token|(?:access|private|encryption|signing|master|auth|app)[_\-]?key)"
        ),
        risk: "medium",
        title: "Generic secret assignment",
    },
    Rule {
        id: GENERIC_PASSWORD,
        pattern: assignment!(
            r"[A-Z0-9_.\-]{0,64}(?:password|passwd|passphrase)|(?:[A-Z0-9_.\-]{0,64}[_.\-])?(?:pass|pwd)"
        ),
        risk: "medium",
        title: "Password assignment",
    },
];

// compiled is a parallel slice of compiled regexes. Built lazily by
// scan_line() the first time a rule fires; rules with malformed
// patterns (which would be a bug here, but we'd rather skip than
// panic in the wasm sandbox) compile to None and are silently
// dropped at scan time.
fn compiled() -> &'static Vec<Option<Regex>> {
    static CELL: OnceLock<Vec<Option<Regex>>> = OnceLock::new();
    CELL.get_or_init(|| {
        RULES
            .iter()
            .map(|r| Regex::new(r.pattern).ok())
            .collect()
    })
}

/// Syntax is how a text writes its values.
#[derive(Clone, Copy, PartialEq)]
pub enum Syntax {
    /// A value may stand without quotes: .env, YAML, properties, shell.
    Plain,
    /// Python, PHP and JavaScript, where that is a variable or a call.
    Code,
}

impl Syntax {
    /// of tells it by the name of a file.
    pub fn of(path: &str) -> Syntax {
        let code = [".py", ".php", ".python_history", ".node_repl_history"];
        match code.iter().any(|end| path.to_ascii_lowercase().ends_with(end)) {
            true => Syntax::Code,
            false => Syntax::Plain,
        }
    }
}

/// is_placeholder: a value that stands for a secret but is none, such as
/// changeme, <password>, ${VAR} or the path of a file with the secret.
pub fn is_placeholder(value: &str) -> bool {
    const IS: &[&str] = &[
        "none", "null", "true", "false", "undefined", "empty", "required", "optional", "enabled", "disabled",
    ];
    const HAS: &[&str] = &["changeme", "change_me", "change-me", "changethis", "change_this", "change-this", "example", "placeholder", "://"];
    const STARTS: &[&str] = &[
        "$", "{{", "<%", "enc(", "{cipher}", "!vault", "vault:", "file:", "env:", "/", "./", "~/", "your", "replace", "insert", "todo",
        "fixme", "dummy", "redacted", "[redacted",
    ];
    const WRAPPED: &[(&str, &str)] = &[("<", ">"), ("[", "]"), ("{", "}"), ("%", "%"), ("%(", ")s"), ("@", "@"), ("__", "__")];
    let v = value.to_lowercase();
    let first = v.chars().next();
    v.is_empty()
        || v.len() > 2 && v.chars().all(|c| Some(c) == first)
        || v.contains("${")
        || v.contains("$(")
        || IS.contains(&v.as_str())
        || HAS.iter().any(|p| v.contains(p))
        || STARTS.iter().any(|p| v.starts_with(p))
        || WRAPPED.iter().any(|(a, b)| v.starts_with(a) && v.ends_with(b))
}

/// is_secret judges the value of a pattern that names one. A name such as
/// "token" says less than "password", so its value has to look like one.
fn is_secret(rule: &Rule, m: &Captures, line: &str, syntax: Syntax) -> bool {
    let bare = m.name("bare");
    let Some(value) = bare.or(m.name("double")).or(m.name("single")).map(|v| v.as_str()) else {
        return true;
    };
    if value.len() < 4 || value.contains(char::is_whitespace) || is_placeholder(value) {
        return false;
    }
    if !rule.id.starts_with("generic-") {
        return true;
    }
    let comment = ["#", "// ", ";", "/*", "* ", "<!--"].iter().any(|c| line.trim_start().starts_with(c));
    let expression = bare.is_some() && (syntax == Syntax::Code || value.contains('('));
    // 'name', 'value' only counts in define(): elsewhere it is a list.
    let list = m["keep"].trim_end().ends_with(',') && !line[..m.get(0).map_or(0, |g| g.start())].trim_end_matches(['"', '\'', ' ']).ends_with("define(");
    let long = value.len() >= 16 || value.len() >= 8 && value.contains(|c: char| c.is_ascii_digit());
    !comment && !expression && !list && (long || rule.id == GENERIC_PASSWORD)
}

/// scan_line returns (rule_index, evidence) of the first rule that matches
/// the line, or None. We stop at the first match per line to keep findings
/// scannable in the UI — a long line with several credential-shaped tokens
/// still produces one finding.
pub fn scan_line(line: &str, syntax: Syntax) -> Option<(usize, String)> {
    compiled().iter().zip(RULES).enumerate().find_map(|(i, (re, rule))| {
        let m = re.as_ref()?.captures_iter(line).find(|m| is_secret(rule, m, line, syntax))?;
        Some((i, rule.evidence(&m)))
    })
}

/// scan_text walks `text` line-by-line (1-indexed). Each match yields
/// (rule_index, line_number_1based, evidence).
pub fn scan_text(text: &str, syntax: Syntax) -> Vec<(usize, usize, String)> {
    let mut out = Vec::new();
    for (i, line) in text.lines().enumerate() {
        if let Some((rule_idx, m)) = scan_line(line, syntax) {
            out.push((rule_idx, i + 1, m));
        }
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    fn rule_id_of(idx: usize) -> &'static str {
        RULES[idx].id
    }

    fn must_match(line: &str, expected_id: &str) {
        let m = scan_line(line, Syntax::Plain);
        assert!(m.is_some(), "expected match for {expected_id} in: {line}");
        let (idx, _) = m.unwrap();
        assert_eq!(
            rule_id_of(idx),
            expected_id,
            "wrong rule fired on line: {line}"
        );
    }

    fn must_not_match(line: &str) {
        let m = scan_line(line, Syntax::Plain);
        assert!(m.is_none(), "unexpected match: {:?} on line: {line}", m);
    }

    #[test]
    fn aws_access_token() {
        must_match("export AWS_KEY=AKIAIOSFODNN7EXAMPLE", "aws-access-token");
        must_match("ASIAIOSFODNN7EXAMPLE", "aws-access-token");
    }

    #[test]
    fn gcp_api_key() {
        must_match(
            "GOOGLE_API_KEY=AIzaSyC1234567890abcdefghijklmnopqrstuv",
            "gcp-api-key",
        );
    }

    // Test fixtures below are split with `concat!` so the literal
    // never appears as a contiguous run of characters in source —
    // GitHub's push-protection secret scanner would otherwise flag
    // these synthetic tokens (which match real-token regex even
    // though they're hand-typed).
    const A20: &str = "aaaaaaaaaaaaaaaaaaaa"; // 20 chars
    const A22: &str = "aaaaaaaaaaaaaaaaaaaaaa"; // 22 chars
    const A24: &str = "aaaaaaaaaaaaaaaaaaaaaaaa"; // 24 chars
    const A36: &str = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"; // 36 chars

    #[test]
    fn stripe_live_key() {
        let s = concat!("sk_", "live_") .to_string() + A24;
        must_match(&s, "stripe-live-key");
    }

    #[test]
    fn github_tokens_all_prefixes() {
        for (prefix, id) in [
            (concat!("gh", "p_"), "github-pat"),
            (concat!("gh", "o_"), "github-oauth"),
            (concat!("gh", "s_"), "github-server"),
            (concat!("gh", "u_"), "github-user"),
            (concat!("gh", "r_"), "github-refresh"),
        ] {
            let token = format!("{prefix}{A36}");
            must_match(&format!("export X={token}"), id);
        }
    }

    #[test]
    fn slack_tokens() {
        // xoxb / xoxp bot/user-token shape, assembled at runtime.
        let bot = format!("{}-1234567890-1234567890-{}", concat!("xo", "xb"), A20);
        must_match(&bot, "slack-bot-token");
        let user = format!(
            "{}-1234567890-1234567890-1234567890-{}",
            concat!("xo", "xp"),
            A20
        );
        must_match(&user, "slack-user-token");
        let app = format!("{}-1-A0B1C2D3E4F-1234567890-{}", concat!("xa", "pp"), A20);
        must_match(&app, "slack-app-token");
        let legacy = format!("{}-2-{}", concat!("xo", "xa"), A20);
        must_match(&legacy, "slack-legacy-workspace-token");
        // Slack webhook URL: split the host so the static literal
        // doesn't trip "slack webhook URL" detectors.
        let webhook = format!(
            "https://hooks.{}.com/services/T01ABC/B02DEF/{}",
            "slack",
            A22
        );
        must_match(&webhook, "slack-webhook");
    }

    #[test]
    fn jwt() {
        must_match(
            "Authorization: eyJabcdef.eyJklmnopqrstuv.signaturepart",
            "jwt",
        );
    }

    #[test]
    fn bearer_token() {
        must_match("Bearer abcdef1234567890ABCDEF.signature", "bearer-token");
    }

    #[test]
    fn npm_token() {
        must_match(
            "//registry.npmjs.org/:_authToken=npm_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
            "npm-token",
        );
    }

    #[test]
    fn private_keys_block_marker() {
        must_match("-----BEGIN RSA PRIVATE KEY-----", "private-key-rsa");
        must_match("-----BEGIN OPENSSH PRIVATE KEY-----", "private-key-openssh");
        must_match("-----BEGIN EC PRIVATE KEY-----", "private-key-ec");
    }

    #[test]
    fn telegram_bot_token() {
        must_match("12345678:AAaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "telegram-bot-token");
    }

    #[test]
    fn discord_webhook() {
        must_match(
            "https://discord.com/api/webhooks/123456789/aaaaaaaaaaaaaaaaaaaaaaaaaa",
            "discord-webhook",
        );
        must_match(
            "https://discordapp.com/api/webhooks/123456789/aaaaaaaaaaaaaaaaaaaaaaaaaa",
            "discord-webhook",
        );
    }

    #[test]
    fn vault_token() {
        must_match("VAULT_TOKEN=hvs.AAAAAQLm5_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "vault-token");
    }

    #[test]
    fn basic_auth_url() {
        must_match("https://user:p@ssw0rd@api.example.com/v1", "basic-auth-url");
    }

    #[test]
    fn generic_api_key_quoted() {
        must_match(
            r#"api_key="abcdefghijklmnopqrst""#,
            "generic-api-key",
        );
    }

    #[test]
    fn assignments_with_a_secret() {
        for (line, id) in [
            (r#"    "PASSWORD": "hunter2","#, "generic-password"),
            (r#"'PASSWORD': 'pa$$ w'"#, ""),
            ("DB_PASSWORD=hunter2", "generic-password"),
            ("DB_PASSWORD=123456", "generic-password"),
            ("export DB_PASS='pa$$word'", "generic-password"),
            ("password: hunter2 # old", "generic-password"),
            ("spring.datasource.password=hunter2", "generic-password"),
            (r#""Default": "Server=db;User Id=sa;Password=hunter2;""#, "generic-password"),
            (r#"PAYMENT_API_KEY="abcd1234efgh""#, "generic-api-key"),
            ("PAYMENT_API_KEY=abcd1234efgh", "generic-api-key"),
            ("apiKey: abcd1234efgh", "generic-api-key"),
            ("API_KEY=invented-for-this-demo", "generic-api-key"),
            (r#"SECRET_KEY = "django-insecure-(x$1)abc""#, "generic-secret"),
            (r#""ClientSecret": "abcd1234efgh""#, "generic-secret"),
            ("GITEA_TOKEN=abcd1234efgh", "generic-secret"),
            // The first value is none, the second is.
            ("password=changeme DB_PASSWORD=hunter2", "generic-password"),
        ] {
            let found = scan_line(line, Syntax::Plain).map_or("", |(i, _)| rule_id_of(i));
            assert_eq!(found, id, "{line}");
        }
        let php = "define('DB_PASSWORD', 'hunter2');";
        assert_eq!(scan_line(php, Syntax::Code).unwrap().1, "DB_PASSWORD', ****");
    }

    #[test]
    fn assignments_without_a_secret() {
        for line in [
            "DB_PASSWORD=",
            r#"DB_PASSWORD="""#,
            r#""PASSWORD": "","#,
            "DB_PASSWORD=changeme",
            "DB_PASSWORD=ChangeMe123",
            "DB_PASSWORD=<password>",
            "DB_PASSWORD=${VAR}",
            "DB_PASSWORD=$VAR",
            r#"password: "{{ db_password }}""#,
            "password: ${DB_PASSWORD:secret}",
            "password: %env(DB_PASSWORD)%",
            "password: ENC(abcdefgh12345678)",
            "password: null",
            "DB_PASSWORD=xxxxxxxx",
            "DB_PASSWORD=********",
            "API_KEY=your-api-key-goes-here1",
            "# DB_PASSWORD=hunter2",
            "// \"password\": \"hunter2\"",
            "PASSWORD_MIN_LENGTH=12345678",
            "DB_PASSWORD_FILE=/run/secrets/db",
            "DB_PASSWORD=/run/secrets/db",
            "TOKEN_URL=https://auth.test/token",
            "token: https://auth.test/oauth2/token",
            "token: bearer",
            "max_token: 4096",
            r#""password": "Enter your password""#,
            r#"fields = ["password", "username1234567890"]"#,
            "PWD=/srv/app",
            "bypass=always1234",
            "if [ \"$PASSWORD\" == \"\" ]; then",
            "DATABASE_URL=postgres://user:<password>@db/shop",
            "DATABASE_URL=postgres://user:${DB_PASSWORD}@db/shop",
            "DATABASE_URL=postgres://user:changeme@db/shop",
            "PROXY=http://localhost:3128/a@b",
        ] {
            must_not_match(line);
        }
        // In code only a string is a value.
        for line in ["PASSWORD = os.environ1", "password = config.db_password1", "secret = get_secret('a1b2c3d4e5')"] {
            assert!(scan_line(line, Syntax::Code).is_none(), "{line}");
        }
        assert!(scan_line("password = getpass(prompt1)", Syntax::Plain).is_none());
    }

    #[test]
    fn evidence_shows_no_short_value() {
        for (line, want) in [
            (r#""PASSWORD": "hunter2","#, r#"PASSWORD": ****"#),
            ("DB_PASSWORD=hunter2", "DB_PASSWORD=****"),
            ("x https://user:p@ssw0rd@api.test/v1", "https://****"),
            ("AKIAIOSFODNN7EXAMPLE", "AKIA****MPLE"),
        ] {
            assert_eq!(scan_line(line, Syntax::Plain).unwrap().1, want);
        }
        assert_eq!(redact("12345678"), "********");
        assert_eq!(redact("密码密码密码密码密码"), "密码密码****密码密码");
    }

    #[test]
    fn syntax_by_file_name() {
        assert!(Syntax::of("/srv/a/settings.py") == Syntax::Code);
        assert!(Syntax::of("/srv/a/wp-config.PHP") == Syntax::Code);
        assert!(Syntax::of("/srv/a/.env") == Syntax::Plain);
    }

    #[test]
    fn every_pattern_compiles() {
        assert!(compiled().iter().all(Option::is_some));
    }

    #[test]
    fn anthropic_api_key() {
        // Real keys are 80+ chars; min in the regex is 40 to keep test
        // strings tractable.
        let line = "ANTHROPIC_KEY=sk-ant-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";
        must_match(line, "anthropic-api-key");
    }

    #[test]
    fn no_match_on_clean_line() {
        must_not_match("plain text with no credentials");
        must_not_match("// this is a comment");
        must_not_match("foo = 'bar'");
    }

    #[test]
    fn aws_short_token_skipped() {
        // AKIA prefix needs 16 [0-9A-Z] after — a too-short token shouldn't fire.
        must_not_match("AKIA01234567");
    }

    #[test]
    fn scan_text_returns_line_numbers() {
        let text = "line 1 nothing\nline 2 ghp_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\nline 3 nothing\n";
        let hits = scan_text(text, Syntax::Plain);
        assert_eq!(hits.len(), 1);
        assert_eq!(hits[0].1, 2); // line number
        assert_eq!(rule_id_of(hits[0].0), "github-pat");
    }
}

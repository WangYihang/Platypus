//! Public key blobs, authorized_keys lines, known_hosts counts and the
//! header of private key files. All pure functions over bytes.

use crate::text::{redact_env, Clean};
use base64::engine::general_purpose::{STANDARD, STANDARD_NO_PAD};
use base64::Engine;
use serde::Serialize;
use sha2::{Digest, Sha256};

/// fingerprint is what `ssh-keygen -lf` prints: SHA256 of the blob,
/// base64 without padding.
pub fn fingerprint(blob: &[u8]) -> String {
    format!("SHA256:{}", STANDARD_NO_PAD.encode(Sha256::digest(blob)))
}

pub fn sha256_hex(data: &[u8]) -> String {
    Sha256::digest(data)
        .iter()
        .map(|b| format!("{b:02x}"))
        .collect()
}

/// Reads RFC 4251 strings (u32 length + bytes).
struct Wire<'a>(&'a [u8]);

impl<'a> Wire<'a> {
    fn string(&mut self) -> Option<&'a [u8]> {
        let len = u32::from_be_bytes(self.0.get(..4)?.try_into().ok()?) as usize;
        let out = self.0.get(4..len.checked_add(4)?)?;
        self.0 = &self.0[4 + len..];
        Some(out)
    }

    /// The bit length of an mpint.
    fn mpint_bits(&mut self) -> Option<u32> {
        let raw = self.string()?;
        let first = raw.iter().position(|b| *b != 0)?;
        let whole = (raw.len() - first - 1) as u32 * 8;
        Some(whole + 8 - raw[first].leading_zeros())
    }
}

#[derive(Debug, Clone, PartialEq)]
pub struct PublicKey {
    pub key_type: String,
    /// None for a key type this plugin does not know.
    pub bits: Option<u32>,
    pub fingerprint: String,
}

fn valid_type(name: &str) -> bool {
    let ok = |b: u8| b.is_ascii_alphanumeric() || matches!(b, b'-' | b'.' | b'@' | b'_');
    !name.is_empty() && name.len() <= 64 && name.bytes().all(ok)
}

/// parse_public_key checks a base64 key against the type written before
/// it. The error is a fixed reason that quotes nothing.
pub fn parse_public_key(key_type: &str, b64: &str) -> Result<PublicKey, &'static str> {
    if !valid_type(key_type) {
        return Err("not a key type");
    }
    let blob = STANDARD
        .decode(b64)
        .map_err(|_| "key is not valid base64")?;
    let mut wire = Wire(&blob);
    let inner = wire.string().ok_or("key data is truncated or malformed")?;
    if inner != key_type.as_bytes() {
        return Err("key data does not match its type");
    }
    if key_type.contains("-cert-v0") {
        return Err("a certificate, not a public key");
    }
    let bits = key_bits(key_type, &mut wire).map_err(|()| "key data is truncated or malformed")?;
    Ok(PublicKey {
        key_type: key_type.to_string(),
        bits,
        fingerprint: fingerprint(&blob),
    })
}

fn key_bits(key_type: &str, wire: &mut Wire) -> Result<Option<u32>, ()> {
    let bits = match key_type {
        "ssh-rsa" => {
            wire.string().ok_or(())?; // public exponent
            wire.mpint_bits()
        }
        "ssh-dss" => wire.mpint_bits(),
        "ssh-ed25519" | "sk-ssh-ed25519@openssh.com" => {
            wire.string().filter(|k| k.len() == 32).map(|_| 256)
        }
        "ecdsa-sha2-nistp256" | "sk-ecdsa-sha2-nistp256@openssh.com" => {
            ec_bits(wire, b"nistp256", 256)
        }
        "ecdsa-sha2-nistp384" => ec_bits(wire, b"nistp384", 384),
        "ecdsa-sha2-nistp521" => ec_bits(wire, b"nistp521", 521),
        _ => return Ok(None),
    };
    bits.map(Some).ok_or(())
}

fn ec_bits(wire: &mut Wire, curve: &[u8], bits: u32) -> Option<u32> {
    let point = 1 + 2 * (bits as usize).div_ceil(8);
    (wire.string()? == curve && wire.string()?.len() == point).then_some(bits)
}

/// One "name" or name="value" option before a key.
#[derive(Serialize, Debug, Clone, PartialEq)]
pub struct KeyOption {
    pub name: String,
    pub value: Option<String>,
    /// Whether OpenSSH knows the option; it refuses a key with one it
    /// does not know.
    pub known: bool,
}

#[derive(Debug, Clone, PartialEq)]
pub struct AuthorizedKey {
    pub key: PublicKey,
    pub options: Vec<KeyOption>,
    pub comment: String,
    pub truncated: bool,
}

#[derive(Debug, PartialEq)]
pub enum KeyLine {
    Blank,
    Key(Box<AuthorizedKey>),
    Invalid(&'static str),
}

const KNOWN_OPTIONS: &[&str] = &[
    "agent-forwarding",
    "cert-authority",
    "command",
    "environment",
    "expiry-time",
    "from",
    "no-agent-forwarding",
    "no-port-forwarding",
    "no-pty",
    "no-touch-required",
    "no-user-rc",
    "no-x11-forwarding",
    "permitlisten",
    "permitopen",
    "port-forwarding",
    "principals",
    "pty",
    "restrict",
    "touch-required",
    "tunnel",
    "user-rc",
    "verify-required",
    "x11-forwarding",
];
const MAX_OPTIONS: usize = 64;
const MAX_LINE_TEXT: usize = 3072;
const MAX_COMMENT: usize = 256;

fn is_blank(c: char) -> bool {
    matches!(c, ' ' | '\t')
}

pub fn parse_authorized_line(raw: &[u8]) -> KeyLine {
    // For sshd a line ends at a NUL.
    let raw = raw.split(|b| *b == 0).next().unwrap_or_default();
    let line = String::from_utf8_lossy(raw);
    match parse_line(&line) {
        KeyLine::Invalid(_) if line.contains("PRIVATE KEY-----") => {
            KeyLine::Invalid("private key data in a public key file")
        }
        parsed => parsed,
    }
}

/// parse_line parses one authorized_keys line the way sshd does: "type
/// key comment", else "options type key comment".
fn parse_line(line: &str) -> KeyLine {
    let line = line.trim_matches([' ', '\t', '\r', '\n']);
    if line.is_empty() || line.starts_with('#') {
        return KeyLine::Blank;
    }
    if let Ok((key, comment)) = split_key(line) {
        return finish(key, &[], comment);
    }
    let Some(end) = options_end(line) else {
        return KeyLine::Invalid("unterminated quote in options");
    };
    let (options, rest) = line.split_at(end);
    if rest.trim_start_matches(is_blank).is_empty() {
        return KeyLine::Invalid("no key on the line");
    }
    // "ssh-ed25519 <bad key>" reads as options followed by a bad type;
    // report what is wrong with the key instead.
    if options.starts_with("ssh-") || options.starts_with("ecdsa-") || options.starts_with("sk-") {
        if let Err(reason) = split_key(line) {
            return KeyLine::Invalid(reason);
        }
    }
    if options.bytes().all(|b| b.is_ascii_digit()) {
        return KeyLine::Invalid("SSH protocol 1 key");
    }
    match split_key(rest.trim_start_matches(is_blank)) {
        Ok((key, comment)) => finish(key, &split_options(options), comment),
        Err(reason) => KeyLine::Invalid(reason),
    }
}

fn split_key(s: &str) -> Result<(PublicKey, &str), &'static str> {
    let (key_type, rest) = s.split_once(is_blank).ok_or("no key on the line")?;
    let rest = rest.trim_start_matches(is_blank);
    let (b64, comment) = rest.split_once(is_blank).unwrap_or((rest, ""));
    // Up to OpenSSH 7.6 a type has a short name too.
    let key_type = match key_type.to_ascii_lowercase().as_str() {
        "rsa" => "ssh-rsa",
        "dsa" => "ssh-dss",
        "ed25519" => "ssh-ed25519",
        _ => key_type,
    };
    // sshd skips these inside a key.
    let b64 = b64.replace(['\r', '\u{b}', '\u{c}'], "");
    Ok((parse_public_key(key_type, &b64)?, comment.trim()))
}

fn finish(key: PublicKey, options: &[(&str, Option<String>)], comment: &str) -> KeyLine {
    let mut clean = Clean::new(MAX_LINE_TEXT);
    let comment = clean.text(comment, MAX_COMMENT);
    let mut out = Vec::new();
    for (name, value) in options.iter().take(MAX_OPTIONS) {
        let lower = name.to_ascii_lowercase();
        let value = match value {
            Some(v) if lower == "environment" => Some(redact_env(v)),
            v => v.clone(),
        };
        out.push(KeyOption {
            known: KNOWN_OPTIONS.contains(&lower.as_str()),
            name: clean.text(&lower, 64),
            value: value.map(|v| clean.text(&v, 1024)),
        });
    }
    KeyLine::Key(Box::new(AuthorizedKey {
        key,
        options: out,
        comment,
        truncated: clean.truncated || options.len() > MAX_OPTIONS,
    }))
}

/// options_end is where the options stop: the first blank outside
/// quotes. None when a quote is left open.
fn options_end(line: &str) -> Option<usize> {
    let mut quoted = false;
    let mut escaped = false;
    for (i, c) in line.char_indices() {
        match c {
            '"' if !escaped => quoted = !quoted,
            c if is_blank(c) && !quoted => return Some(i),
            _ => {}
        }
        escaped = c == '\\' && !escaped;
    }
    (!quoted).then_some(line.len())
}

fn split_options(s: &str) -> Vec<(&str, Option<String>)> {
    let mut out = Vec::new();
    let mut start = 0;
    let (mut quoted, mut escaped) = (false, false);
    for (i, c) in s.char_indices().chain([(s.len(), ',')]) {
        match c {
            '"' if !escaped => quoted = !quoted,
            ',' if !quoted || i == s.len() => {
                out.extend(split_option(&s[start..i]));
                start = i + 1;
            }
            _ => {}
        }
        escaped = c == '\\' && !escaped;
    }
    out
}

fn split_option(s: &str) -> Option<(&str, Option<String>)> {
    if s.is_empty() {
        return None;
    }
    let Some((name, value)) = s.split_once('=') else {
        return Some((s, None));
    };
    let value = value.strip_prefix('"').unwrap_or(value);
    let value = value.strip_suffix('"').unwrap_or(value);
    Some((name, Some(value.replace("\\\"", "\""))))
}

/// Counts of a known_hosts file; no names leave the plugin.
#[derive(Default, Debug, PartialEq)]
pub struct KnownHostCounts {
    pub total: usize,
    pub hashed: usize,
}

pub fn count_known_hosts(data: &[u8]) -> KnownHostCounts {
    let mut counts = KnownHostCounts::default();
    for line in data.split(|b| *b == b'\n') {
        let line = line.trim_ascii();
        if line.is_empty() || line[0] == b'#' {
            continue;
        }
        let mut hosts = line;
        if line[0] == b'@' {
            // A @cert-authority or @revoked marker comes first.
            let end = line.iter().position(u8::is_ascii_whitespace);
            hosts = line[end.unwrap_or(line.len())..].trim_ascii_start();
        }
        counts.total += 1;
        counts.hashed += hosts.starts_with(b"|1|") as usize;
    }
    counts
}

/// How much of a key file is read to tell whether it is encrypted.
pub const PRIVATE_KEY_HEAD: usize = 512;

#[derive(Debug, PartialEq, Clone, Copy)]
pub enum PrivateKeyHead {
    NotAKey,
    /// Whether it is encrypted, when the header says.
    Key(Option<bool>),
}

/// classify_private_key looks at the first bytes of a file. It returns
/// nothing but the verdict.
pub fn classify_private_key(head: &[u8]) -> PrivateKeyHead {
    let text = String::from_utf8_lossy(&head[..head.len().min(PRIVATE_KEY_HEAD)]);
    let text = text.trim_start();
    if text.starts_with("PuTTY-User-Key-File-") {
        let cipher = text.lines().find_map(|l| l.strip_prefix("Encryption:"));
        return PrivateKeyHead::Key(cipher.map(|c| c.trim() != "none"));
    }
    let Some(begin) = text.find("-----BEGIN ") else {
        let ssh1 = text.starts_with("SSH PRIVATE KEY FILE FORMAT 1");
        return if ssh1 {
            PrivateKeyHead::Key(None)
        } else {
            PrivateKeyHead::NotAKey
        };
    };
    let label = &text[begin + "-----BEGIN ".len()..];
    let Some((label, body)) = label.split_once("-----") else {
        return PrivateKeyHead::NotAKey;
    };
    match label {
        "OPENSSH PRIVATE KEY" => PrivateKeyHead::Key(openssh_encrypted(body)),
        "ENCRYPTED PRIVATE KEY" => PrivateKeyHead::Key(Some(true)),
        "PRIVATE KEY" => PrivateKeyHead::Key(Some(false)),
        l if l.ends_with(" PRIVATE KEY") => {
            PrivateKeyHead::Key(Some(body.contains("Proc-Type: 4,ENCRYPTED")))
        }
        _ => PrivateKeyHead::NotAKey,
    }
}

/// The cipher name is the first field of the openssh-key-v1 format.
fn openssh_encrypted(body: &str) -> Option<bool> {
    let b64: String = body
        .chars()
        .filter(|c| !c.is_whitespace())
        .take(64)
        .collect();
    let raw = STANDARD.decode(b64.get(..b64.len() / 4 * 4)?).ok()?;
    let cipher = Wire(raw.strip_prefix(b"openssh-key-v1\0")?).string()?;
    Some(cipher != b"none")
}

#[cfg(test)]
pub mod tests {
    use super::*;

    // Made with ssh-keygen (OpenSSH_9.6p1); the fingerprints are the
    // output of `ssh-keygen -lf` on the same files.
    pub const ED25519: &str =
        "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIJHIZCySbVkvz7WepTJAUSURwAQWdltwis1Rns+UyYG4";
    pub const ED25519_FP: &str = "SHA256:dWKmZXx5DJBFBIxeiK1/BrW2E4wfewN5EqOvoJDb0X0";
    const P256: &str = "ecdsa-sha2-nistp256 AAAAE2VjZHNhLXNoYTItbmlzdHAyNTYAAAAIbmlzdHAyNTYAAABBBJpg958kwZYNnS50/Kt4lWzkAywzH4AHTpZ7O+mDWQvHjvOcmoVkA91UgZxmsDc0BW3xQ8AOKneXlq2enK97qeM=";
    const P384: &str = "ecdsa-sha2-nistp384 AAAAE2VjZHNhLXNoYTItbmlzdHAzODQAAAAIbmlzdHAzODQAAABhBAwIvhDA76cq5JeAXIYlwtY+2k2qZXTzkXIm9xoR9owzolYaStD3qVn+8cavayxarjPXGH+X8nGc8nZ9lkMd+I2BLQrC0o7mIJku8lKB84YFaXJw9Ag2ITlFHuI0IlgZxg==";
    const P521: &str = "ecdsa-sha2-nistp521 AAAAE2VjZHNhLXNoYTItbmlzdHA1MjEAAAAIbmlzdHA1MjEAAACFBADjhbJDTjxrIp+49szqGG8+vtDGNW/Kbr/vOBmIBun0xDPxHGxqu89Joza5l1K33SJJEGelQw1FSuc4AhGdALUMggDqGLtl4GHKqEWHExZWEO6cdLCatV515wSk0qNampcFw/pI9b7UFCiQ9T4w3WnLAa/rIZJqBT11Pl9ytxQpDxS+3g==";
    const RSA2048: &str = "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABAQC0/cw96xdlCbk2odxTYtD2JgjIpBW0H54DX2IUypUCyusa0cIvETDmJ1W5eCdTKBxeEEIamEoj1YBN9JVeHBMYacPG3T8dRf2DOWJHZPnIWFhZn6Dsqkqno4bgZH57ztj9Yt+2BD0mXvYNyhtpI42gwLVLPZhM5/KwGy22eff5cBTxmwm/Y29f20DX+6711wDrOPZ50ygMi8RluJ64xaIBGWIxOsPuetJ5md2psmePsu9G/4l5SmXPUMx9Ce/R8fyhhuQibk3E22jrnc4z+n+IXxtXn5vKae1xV1U7EeaENiqMDgz4n1VRS1dj2RMQNy5kCBXWtkwhEH3TOX0uGYXV";

    fn key(line: &str) -> AuthorizedKey {
        match parse_authorized_line(line.as_bytes()) {
            KeyLine::Key(k) => *k,
            other => panic!("{line}: {other:?}"),
        }
    }

    fn invalid(line: &str) -> &'static str {
        match parse_authorized_line(line.as_bytes()) {
            KeyLine::Invalid(reason) => reason,
            other => panic!("{line}: {other:?}"),
        }
    }

    #[test]
    fn fingerprints_match_ssh_keygen() {
        for (line, bits, want) in [
            (ED25519, 256, ED25519_FP),
            (
                P256,
                256,
                "SHA256:QuqJr27VNlVTh6YevdRCh+zk6y+lUm3Lnop3rjtiMrU",
            ),
            (
                P384,
                384,
                "SHA256:3aQ8Xmq3YHpwzM/5baYCT8Shp3U3ViU2Br7GKSC+91M",
            ),
            (
                P521,
                521,
                "SHA256:qMq6z6wzfmaOV/EQzy51KlyJNSItgi/bY3AHaklaNtE",
            ),
            (
                RSA2048,
                2048,
                "SHA256:mQkJRe3LUn95ytljCmkb8LFjoK8j3jqgVAXtw3C101g",
            ),
        ] {
            let k = key(line);
            assert_eq!(k.key.fingerprint, want);
            assert_eq!(k.key.bits, Some(bits));
            assert_eq!(k.key.key_type, line.split(' ').next().unwrap());
        }
    }

    #[test]
    fn options_and_comment() {
        let line = format!(
            r#"  restrict,Command="echo \"a, b\" c",from="10.0.0.0/8,!10.1.1.1",environment="TOKEN=hunter2",frob {ED25519}  me@host  two "#
        );
        let k = key(&line);
        let opt = |name: &str, value: Option<&str>, known| KeyOption {
            name: name.into(),
            value: value.map(Into::into),
            known,
        };
        assert_eq!(
            k.options,
            [
                opt("restrict", None, true),
                opt("command", Some(r#"echo "a, b" c"#), true),
                opt("from", Some("10.0.0.0/8,!10.1.1.1"), true),
                opt("environment", Some("TOKEN=[redacted]"), true),
                opt("frob", None, false),
            ]
        );
        assert_eq!(k.comment, "me@host  two");
        assert!(!k.truncated);
        assert_eq!(key(&format!("{ED25519}\r\n")).comment, "");
    }

    #[test]
    fn keys_are_read_as_sshd_does() {
        let (head, tail) = ED25519.split_at(30);
        for odd in ["\r", "\u{b}", "\u{c}"] {
            assert_eq!(key(&format!("{head}{odd}{tail}")).key, key(ED25519).key);
        }
        let k = key(&format!("no-pty {ED25519}\0 more"));
        assert_eq!(
            (k.key.fingerprint.as_str(), k.comment.as_str()),
            (ED25519_FP, "")
        );
        let short = ED25519.replacen("ssh-ed25519", "ED25519", 1);
        assert_eq!(key(&short).key, key(ED25519).key);
        assert_eq!(parse_authorized_line(b"\0ssh-ed25519"), KeyLine::Blank);
    }

    #[test]
    fn huge_options_and_comment_are_cut() {
        let line = format!(
            r#"command="{}",{} {ED25519} {}"#,
            "x".repeat(100_000),
            "no-pty,".repeat(200) + "pty",
            "\u{1}".repeat(9000)
        );
        let k = key(&line);
        assert!(k.truncated);
        assert_eq!(k.options.len(), MAX_OPTIONS);
        assert!(k.comment.len() <= MAX_COMMENT);
        assert_eq!(k.options[0].value.as_ref().unwrap().len(), 1024);
    }

    #[test]
    fn invalid_lines_have_fixed_reasons() {
        let short = &ED25519[..ED25519.len() - 8];
        for (line, want) in [
            ("hello", "no key on the line"),
            ("ssh-ed25519 AAAA!", "key is not valid base64"),
            ("ssh-ed25519 AAAA", "key data is truncated or malformed"),
            (short, "key data is truncated or malformed"),
            (
                &P256.replacen("nistp256", "nistp384", 1),
                "key data does not match its type",
            ),
            (
                &format!("command=\"x {ED25519}"),
                "unterminated quote in options",
            ),
            ("2048 65537 1234 me", "SSH protocol 1 key"),
            (
                "-----BEGIN OPENSSH PRIVATE KEY-----",
                "private key data in a public key file",
            ),
            (
                "b3BlbnNzaC1rZXktdjEAAAAABG5vbmUAAAAEbm9uZQ",
                "no key on the line",
            ),
        ] {
            assert_eq!(invalid(line), want, "{line}");
        }
        for blank in ["", "   \t", "# comment", "\r"] {
            assert_eq!(parse_authorized_line(blank.as_bytes()), KeyLine::Blank);
        }
        // Every prefix and non-UTF-8 junk parse without a panic.
        let line = format!(r#"command="é\"",from="x" {RSA2048} c"#);
        for n in 0..line.len() {
            parse_authorized_line(&line.as_bytes()[..n]);
        }
        parse_authorized_line(&[0xff, 0xfe, b' ', 0x80, b'"', b',', b'=', 0]);
    }

    #[test]
    fn unknown_but_consistent_type_is_kept() {
        let mut blob = vec![0, 0, 0, 7];
        blob.extend(b"ssh-newxxxx");
        let k = key(&format!("ssh-new {}", STANDARD.encode(&blob)));
        assert_eq!(k.key.bits, None);
        assert_eq!(k.key.fingerprint, fingerprint(&blob));
        let mut huge = vec![0xff, 0xff, 0xff, 0xff];
        huge.extend(b"x");
        assert!(parse_public_key("ssh-rsa", &STANDARD.encode(huge)).is_err());
    }

    #[test]
    fn known_hosts_are_only_counted() {
        let data = b"# c\n\nhost ssh-rsa AAAA\n|1|abc=|def= ssh-ed25519 AAAA\r\n@revoked |1|x|y ssh-rsa A\n@cert-authority\n\xff\xfe\n";
        assert_eq!(
            count_known_hosts(data),
            KnownHostCounts {
                total: 5,
                hashed: 2
            }
        );
        assert_eq!(count_known_hosts(b""), KnownHostCounts::default());
    }

    // Only headers are built here, no key was generated for them.
    pub fn openssh_head(cipher: &str) -> Vec<u8> {
        let mut raw = b"openssh-key-v1\0".to_vec();
        raw.extend((cipher.len() as u32).to_be_bytes());
        raw.extend(cipher.as_bytes());
        raw.extend([0u8; 60]);
        let label = ["OPENSSH", "PRIVATE", "KEY"].join(" ");
        format!("-----BEGIN {label}-----\n{}\n", STANDARD.encode(raw)).into_bytes()
    }

    #[test]
    fn private_key_heads() {
        use PrivateKeyHead::{Key, NotAKey};
        let pem = |label: &str, body: &str| {
            classify_private_key(format!("-----BEGIN {label}PRIVATE KEY-----\n{body}").as_bytes())
        };
        assert_eq!(
            classify_private_key(&openssh_head("none")),
            Key(Some(false))
        );
        assert_eq!(
            classify_private_key(&openssh_head("aes256-ctr")),
            Key(Some(true))
        );
        assert_eq!(pem("OPENSSH ", "!!"), Key(None));
        assert_eq!(pem("RSA ", "AAAA"), Key(Some(false)));
        assert_eq!(
            pem("RSA ", "Proc-Type: 4,ENCRYPTED\nDEK-Info: x"),
            Key(Some(true))
        );
        assert_eq!(pem("ENCRYPTED ", ""), Key(Some(true)));
        assert_eq!(pem("", ""), Key(Some(false)));
        let ppk = |e| format!("PuTTY-User-Key-File-3: ssh-ed25519\r\nEncryption: {e}\r\n");
        assert_eq!(
            classify_private_key(ppk("none").as_bytes()),
            Key(Some(false))
        );
        assert_eq!(
            classify_private_key(ppk("aes256-cbc").as_bytes()),
            Key(Some(true))
        );
        for other in [
            &b""[..],
            b"\xff\x00",
            b"-----BEGIN ",
            b"-----BEGIN CERTIFICATE-----",
            ED25519.as_bytes(),
        ] {
            assert_eq!(classify_private_key(other), NotAKey);
        }
    }
}

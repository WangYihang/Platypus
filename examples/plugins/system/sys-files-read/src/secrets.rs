//! Which files hold a password or a private key, so that their content must
//! not leave the host.

use collector::glob;

/// The names of password files with their backups, such as shadow- and
/// shadow.bak, and of files that hold keys in a form of their own.
const NAMES: &[&str] = &[
    "shadow",
    "gshadow",
    "opasswd",
    "master.passwd",
    "htpasswd",
    ".htpasswd",
];
const ENDINGS: &[&str] = &[
    "*.key",
    "*_key",
    "*.p12",
    "*.pfx",
    "*.jks",
    "*.keystore",
    "*.keytab",
    "*.kdbx",
];

/// In the text of a private key: OpenSSH's body, PuTTY and age.
const MARKS: &[&[u8]] = &[
    b"PRIVATE KEY",
    b"b3BlbnNzaC1rZXkt",
    b"PuTTY-User-Key-File",
    b"AGE-SECRET-KEY-1",
    b"grub.pbkdf2.sha512.",
    b"{SSHA",
    b"{CRYPT}",
];
/// Keys in WireGuard's files.
const SETTINGS: &[&str] = &["privatekey", "presharedkey"];
/// The hashes of crypt(3), as in $6$salt$hash.
const HASHES: &[&str] = &[
    "1", "2a", "2b", "2x", "2y", "5", "6", "7", "y", "gy", "sm3", "apr1", "argon2i", "argon2id",
];

/// by_path says why the file at path is private whatever it holds.
pub fn by_path(path: &str) -> Option<&'static str> {
    let (dir, name) = path.rsplit_once('/').unwrap_or(("", path));
    let of = |known: &str| {
        name.strip_prefix(known)
            .is_some_and(|rest| !rest.starts_with(|c: char| c.is_ascii_alphanumeric()))
    };
    if NAMES.iter().any(|n| of(n)) {
        return Some("password file");
    }
    let key = ENDINGS.iter().any(|e| glob::matches(e, name));
    (key || dir.ends_with("/private")).then_some("private key")
}

/// by_content says why data is private.
pub fn by_content(data: &[u8]) -> Option<&'static str> {
    // UTF-16 has a zero in every second byte.
    let text: Vec<u8> = data.iter().copied().filter(|b| *b != 0).collect();
    if MARKS[..4].iter().any(|m| contains(&text, m)) || der_key(data) {
        return Some("private key");
    }
    let settings = |line: &[u8]| {
        let line = String::from_utf8_lossy(line).to_ascii_lowercase();
        line.split_once('=')
            .is_some_and(|(k, v)| SETTINGS.contains(&k.trim()) && v.trim().len() >= 40)
    };
    if text.split(|b| *b == b'\n').any(settings) {
        return Some("private key");
    }
    let hashed = MARKS[4..].iter().any(|m| contains(&text, m)) || holds_hash(&text);
    (hashed || shadow_like(&text)).then_some("password file")
}

fn contains(data: &[u8], part: &[u8]) -> bool {
    data.windows(part.len()).any(|w| w == part)
}

/// holds_hash finds $id$ with 20 characters or more of a hash after it.
fn holds_hash(text: &[u8]) -> bool {
    let of_hash = |b: &u8| b.is_ascii_alphanumeric() || b"./$=,+-".contains(b);
    text.iter().enumerate().any(|(at, b)| {
        *b == b'$'
            && HASHES.iter().any(|id| {
                let rest = text[at + 1..].strip_prefix(id.as_bytes());
                let hash = rest.and_then(|r| r.strip_prefix(b"$"));
                hash.is_some_and(|h| h.iter().take_while(|b| of_hash(b)).count() >= 20)
            })
    })
}

/// shadow_like knows a line of /etc/shadow under any name: nine fields, the
/// third a day.
fn shadow_like(text: &[u8]) -> bool {
    let line = text.split(|b| *b == b'\n').find(|l| !l.is_empty());
    let fields: Vec<&[u8]> = line.unwrap_or_default().split(|b| *b == b':').collect();
    fields.len() == 9 && !fields[0].is_empty() && fields[2].iter().all(u8::is_ascii_digit)
}

/// der_key knows a key without the text around it: a sequence that starts with
/// the version 0 (RSA, PKCS #8), 1 (EC) or 3 (PKCS #12). A certificate starts
/// with another sequence. Java's keystore has a number of its own.
fn der_key(data: &[u8]) -> bool {
    let body = match data {
        [0xfe, 0xed, 0xfe, 0xed, ..] => return true,
        [0x30, 0x82, _, _, rest @ ..] | [0x30, 0x81, _, rest @ ..] => rest,
        [0x30, len, rest @ ..] if *len < 0x80 => rest,
        _ => return false,
    };
    matches!(body, [0x02, 0x01, 0 | 1 | 3, ..])
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn password_files_and_keys_are_known_by_path() {
        for path in [
            "/etc/shadow",
            "/etc/shadow-",
            "/etc/gshadow.bak",
            "/etc/security/opasswd",
            "/etc/nginx/.htpasswd",
            "/etc/ssh/ssh_host_ed25519_key",
            "/etc/ssl/private/site.pem",
            "/srv/app.key",
        ] {
            assert!(by_path(path).is_some(), "{path}");
        }
        for path in [
            "/etc/passwd",
            "/etc/shadowsocks.conf",
            "/etc/ssh/ssh_host_ed25519_key.pub",
            "/etc/pki/rpm-gpg/RPM-GPG-KEY-rocky",
        ] {
            assert_eq!(by_path(path), None, "{path}");
        }
    }

    #[test]
    fn keys_and_hashes_are_known_by_content() {
        let utf16: Vec<u8> = "-----BEGIN PRIVATE KEY-----"
            .encode_utf16()
            .flat_map(u16::to_le_bytes)
            .collect();
        let wireguard = format!("[Interface]\nPrivateKey = {}=\n", "a".repeat(43));
        for data in [
            b"x: |\n  -----BEGIN OPENSSH PRIVATE KEY-----\n".as_slice(),
            b"-----BEGIN PGP PRIVATE KEY BLOCK-----",
            b"PuTTY-User-Key-File-3: ssh-ed25519",
            &utf16,
            wireguard.as_bytes(),
            b"\x30\x82\x04\xa4\x02\x01\x00\x02\x82",
            b"\x30\x2e\x02\x01\x00\x30",
            b"ann:$6$saltsalt$abcdefghijklmnopqrstuv:1:\n",
            b"password=$2y$05$abcdefghijklmnopqrstuv\n",
            b"password_pbkdf2 root grub.pbkdf2.sha512.10000.AA.BB",
            b"root:*:19700:0:99999:7:::\nbin:*:19700:0:99999:7:::\n",
        ] {
            assert!(by_content(data).is_some(), "{data:?}");
        }
        for data in [
            b"root:x:0:0:root:/root:/bin/bash\n".as_slice(),
            b"-----BEGIN PUBLIC KEY-----\nMIIB\n",
            b"\x30\x82\x03\x55\x30\x82\x02\x3d",
            b"echo $1$2 $HOME/$USER/some/long/path/to/a/file\n",
            b"PrivateKey = \n",
            b"",
        ] {
            assert_eq!(by_content(data), None, "{data:?}");
        }
    }
}

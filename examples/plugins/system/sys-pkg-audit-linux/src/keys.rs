//! The keys that a package manager trusts. Those of dnf and zypper are in the
//! RPM database, which sys-pkg-linux asks for.

use crate::item::{short, File, Key, Source};
use crate::openpgp::{encode, public_keys};
use collector::host::DirEntry;
use std::collections::BTreeSet;

const MAX_FILES: usize = 500;
const MAX_FILE: u64 = 256 * 1024;

pub const APT_KEYRING: &str = "/etc/apt/trusted.gpg";
pub const APT_KEYRINGS: &str = "/etc/apt/trusted.gpg.d";
const PACMAN: &str = "/usr/share/pacman/keyrings";
const APK: &str = "/etc/apk/keys";

/// files returns those that count for all repositories.
pub fn files(src: &mut Source) -> BTreeSet<String> {
    let mut out = BTreeSet::from([APT_KEYRING.to_string()]);
    for (dir, ends) in [
        (APT_KEYRINGS, &[".gpg", ".asc"][..]),
        (PACMAN, &["-trusted"]),
        (APK, &[".pub"]),
    ] {
        let wanted = |e: &DirEntry| ends.iter().any(|end| e.name.ends_with(end));
        let listed = src.list(dir, MAX_FILES).into_iter().filter(wanted);
        out.extend(listed.map(|e| format!("{dir}/{}", e.name)));
    }
    out
}

pub fn load(src: &mut Source, path: &str) {
    let Some(st) = src.file(path) else {
        return;
    };
    src.push(File::new(path, &st));
    if st.size > MAX_FILE {
        src.warn("file_too_large", path, 0, "not read: larger than 256 KiB");
        return;
    }
    let Some(data) = src.bytes(path, &st) else {
        return;
    };
    if path.starts_with(PACMAN) {
        fingerprints(src, path, &data);
    } else if path.starts_with(APK) {
        pem(src, path, &data);
    } else {
        openpgp(src, path, &data);
    }
}

/// openpgp adds the keys of a file, or of a part of it.
pub fn openpgp(src: &mut Source, path: &str, data: &[u8]) {
    match public_keys(data) {
        Err(why) => src.warn("key_not_read", path, 0, why),
        Ok(keys) => {
            for key in keys {
                src.push(Key {
                    manager: "apt",
                    format: "openpgp",
                    data: encode(&key),
                    all_repositories: path == APT_KEYRING || path.starts_with(APT_KEYRINGS),
                    path: path.to_string(),
                });
            }
        }
    }
}

/// fingerprints reads "<fingerprint>:4:" lines.
fn fingerprints(src: &mut Source, path: &str, data: &[u8]) {
    for line in String::from_utf8_lossy(data).lines() {
        let fingerprint = line.split(':').next().unwrap_or_default().trim();
        if fingerprint.len() >= 40 && fingerprint.bytes().all(|b| b.is_ascii_hexdigit()) {
            src.push(Key {
                manager: "pacman",
                format: "fingerprint",
                data: short(fingerprint),
                all_repositories: true,
                path: path.to_string(),
            });
        }
    }
}

fn pem(src: &mut Source, path: &str, data: &[u8]) {
    let text = String::from_utf8_lossy(data);
    let block = text.split_once("-----BEGIN PUBLIC KEY-----");
    let block = block.and_then(|(_, b)| b.split_once("-----END PUBLIC KEY-----"));
    match block {
        Some((body, _)) => src.push(Key {
            manager: "apk",
            format: "pem",
            data: body.split_whitespace().collect(),
            all_repositories: true,
            path: path.to_string(),
        }),
        None => src.warn("key_not_read", path, 0, "not a public key"),
    }
}

//! Certificates in the usual places of servers. Of a file, only the first
//! CERTIFICATE block leaves the host; a private key next to it does not.

use crate::item::{Certificate, Item, Source};
use collector::glob;
use collector::host::DirEntry;
use collector::page::Page;
use collector::text::{clean, MAX_PATH};
use std::collections::BTreeSet;

const LETS_ENCRYPT: &str = "/etc/letsencrypt/live";
const PEM: &[&str] = &["*.pem", "*.crt", "*.cer"];
const DIRS: &[(&str, &[&str])] = &[
    ("/etc/ssl", PEM),
    ("/etc/ssl/certs", PEM),
    ("/etc/pki/tls/certs", PEM),
    ("/etc/nginx/ssl", PEM),
    ("/etc/nginx/certs", PEM),
    ("/etc/apache2/ssl", PEM),
    ("/etc/httpd/ssl", PEM),
    ("/etc/haproxy/certs", PEM),
    ("/etc/kubernetes/pki", &["*.crt"]),
    ("/etc/kubernetes/pki/etcd", &["*.crt"]),
];
/// In the target of links into the system's list of trusted authorities.
const TRUSTED: &[&str] = &["ca-certificates", "ca-trust"];
const MAX_ENTRIES: usize = 1000;
const MAX_FILE: u64 = 256 << 10;
const MAX_BODY: usize = 16 << 10;
/// A file with more is a list of trusted authorities.
const MAX_CHAIN: usize = 20;

const BEGIN: &str = "-----BEGIN CERTIFICATE-----";
const END: &str = "-----END CERTIFICATE-----";

/// directories are those to look in, each once: on Fedora /etc/ssl/certs is
/// a link to another one.
pub fn directories(page: &Page<Item>) -> BTreeSet<String> {
    let all = DIRS.iter().map(|(dir, _)| *dir).chain([LETS_ENCRYPT]);
    let own = all.filter(|dir| page.readlink(dir).is_err() && page.stat(dir).is_ok());
    own.map(String::from).collect()
}

pub fn load(src: &mut Source, dir: &str) {
    let mut trusted = 0;
    let entries = src.list(dir, MAX_ENTRIES);
    if dir == LETS_ENCRYPT {
        for e in entries.iter().filter(|e| e.stat.is_dir) {
            file(src, &format!("{dir}/{}/cert.pem", e.name), &mut trusted);
        }
    }
    let patterns = DIRS
        .iter()
        .find(|(d, _)| *d == dir)
        .map_or(&[][..], |(_, p)| p);
    let named = |e: &&DirEntry| patterns.iter().any(|p| glob::matches(p, &e.name));
    for e in entries.iter().filter(named).filter(|e| !e.stat.is_dir) {
        let path = format!("{dir}/{}", e.name);
        match src.link_target(&path, e) {
            Some(to) if TRUSTED.iter().any(|t| to.contains(t)) => trusted += 1,
            // Another name for a file next to it.
            Some(to) if !to.contains('/') => {}
            _ => file(src, &path, &mut trusted),
        }
    }
    if trusted > 0 {
        src.count("trusted_authorities", trusted);
    }
}

fn file(src: &mut Source, path: &str, trusted: &mut usize) {
    let Some(st) = src.file(path) else { return };
    if st.size > MAX_FILE {
        *trusted += 1;
        return;
    }
    let Some(data) = src.bytes(path, &st) else {
        return;
    };
    let text = String::from_utf8_lossy(&data);
    let blocks = text.matches(BEGIN).count();
    if blocks > MAX_CHAIN {
        *trusted += 1;
        return;
    }
    let first = text
        .split_once(BEGIN)
        .and_then(|(_, rest)| rest.split_once(END));
    let Some((body, _)) = first else {
        if data.first() == Some(&0x30) {
            src.count("binary_certificates", 1);
        }
        return; // Such as dhparam.pem, or a key.
    };
    let der: String = body.split_whitespace().collect();
    let base64 = |b: u8| b.is_ascii_alphanumeric() || b"+/=".contains(&b);
    if der.len() > MAX_BODY || !der.bytes().all(base64) {
        src.warn(
            "not_a_certificate",
            path,
            0,
            "the certificate in it cannot be read",
        );
        return;
    }
    src.push(Certificate {
        path: clean(path, MAX_PATH),
        der,
        more: blocks - 1,
    });
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::collect::tests::{all, in_scope};
    use collector::fake::FakeHost;
    use collector::source::Count;

    fn pem(body: &str) -> String {
        format!("{BEGIN}\n{body}\n{END}\n")
    }

    fn certificate(path: &str, der: &str, more: usize) -> Item {
        Item::Certificate(Certificate {
            path: path.into(),
            der: der.into(),
            more,
        })
    }

    #[test]
    fn the_first_block_and_never_the_key() {
        let key = "-----BEGIN PRIVATE KEY-----\nc2VjcmV0\n-----END PRIVATE KEY-----\n";
        let host = FakeHost::new(in_scope)
            .file(
                "/etc/haproxy/certs/site.pem",
                &format!("{key}{}{}", pem("QUJD\nREVG"), pem("R0hJ")),
            )
            .file("/etc/haproxy/certs/key.pem", key)
            .file(
                "/etc/haproxy/certs/dhparam.pem",
                "-----BEGIN DH PARAMETERS-----\nMII\n",
            )
            .file("/etc/haproxy/certs/odd.pem", &pem("not base64: ?"))
            .file("/etc/haproxy/certs/binary.cer", "0\u{1}")
            .file("/etc/haproxy/certs/readme.txt", &pem("QUJD"));
        let got = all(&host);
        assert_eq!(got.len(), 3, "{got:?}");
        assert_eq!(
            got[0],
            Item::Count(Count {
                name: "binary_certificates",
                value: 1
            })
        );
        assert!(matches!(&got[1], Item::Warning(w) if w.path.ends_with("odd.pem")));
        assert_eq!(
            got[2],
            certificate("/etc/haproxy/certs/site.pem", "QUJDREVG", 1)
        );
        assert!(!serde_json::to_string(&got).unwrap().contains("c2VjcmV0"));
    }

    #[test]
    fn trusted_authorities_are_counted() {
        let host = FakeHost::new(in_scope)
            .link(
                "/etc/ssl/certs/A.pem",
                "/usr/share/ca-certificates/mozilla/A.crt",
            )
            .link("/etc/ssl/certs/snake.crt", "ssl-cert-snakeoil.pem")
            .file(
                "/etc/ssl/certs/ca-certificates.crt",
                &pem("QUJD").repeat(MAX_CHAIN + 1),
            )
            .file("/etc/ssl/certs/ssl-cert-snakeoil.pem", &pem("QUJD"))
            .link("/etc/pki/tls/certs", "/etc/ssl/certs");
        assert_eq!(
            all(&host),
            [
                certificate("/etc/ssl/certs/ssl-cert-snakeoil.pem", "QUJD", 0),
                Item::Count(Count {
                    name: "trusted_authorities",
                    value: 2
                }),
            ]
        );
    }

    #[test]
    fn lets_encrypt_has_the_newest() {
        let host = FakeHost::new(in_scope)
            .file("/etc/letsencrypt/archive/a.example/cert1.pem", &pem("QQ=="))
            .file("/etc/letsencrypt/archive/a.example/cert2.pem", &pem("Qg=="))
            .link(
                "/etc/letsencrypt/live/a.example/cert.pem",
                "/etc/letsencrypt/archive/a.example/cert2.pem",
            )
            .link(
                "/etc/letsencrypt/live/a.example/privkey.pem",
                "/etc/letsencrypt/archive/a.example/privkey2.pem",
            );
        assert_eq!(
            all(&host),
            [certificate(
                "/etc/letsencrypt/live/a.example/cert.pem",
                "Qg==",
                0
            )]
        );
        assert!(!host.opened.borrow().iter().any(|p| p.contains("privkey")));
    }
}

//! The public keys of an OpenPGP file, RFC 9580.

use base64::{engine::general_purpose::STANDARD, Engine};

const PUBLIC_KEY: u8 = 6;
const USER_ID: u8 = 13;
const SECRET_KEYS: [u8; 2] = [5, 7];

/// public_keys returns for each key its packet and that of its first name.
/// Nothing else of the file is kept, and nothing at all of one with a private
/// key.
pub fn public_keys(data: &[u8]) -> Result<Vec<Vec<u8>>, &'static str> {
    if data.get(8..12) == Some(b"KBXf") {
        return Err("a keybox of GnuPG, which is not read");
    }
    // The first bit is always set in a packet, and never in text.
    let binary = data.first().is_some_and(|b| b & 0x80 != 0);
    let data = match binary {
        true => data.to_vec(),
        false => dearmor(&String::from_utf8_lossy(data))?,
    };
    let mut out: Vec<Vec<u8>> = Vec::new();
    let mut named = true;
    let mut rest = &data[..];
    while !rest.is_empty() {
        let (tag, head, len) = header(rest).ok_or("not an OpenPGP key")?;
        let packet = rest.get(..head + len).ok_or("the key is cut off")?;
        rest = &rest[head + len..];
        if SECRET_KEYS.contains(&tag) {
            return Err("not read: it holds a private key");
        } else if tag == PUBLIC_KEY {
            out.push(packet.to_vec());
            named = false;
        } else if tag == USER_ID && !named {
            if let Some(key) = out.last_mut() {
                key.extend(packet);
            }
            named = true;
        }
    }
    Ok(out)
}

/// header returns the kind of a packet, and the length of its header and of
/// its body.
fn header(data: &[u8]) -> Option<(u8, usize, usize)> {
    let first = *data.first()?;
    if first & 0x80 == 0 {
        return None;
    }
    let number = |from: usize, len: usize| {
        let bytes = data.get(from..from + len)?;
        Some(bytes.iter().fold(0, |n, b| n << 8 | usize::from(*b)))
    };
    if first & 0x40 == 0 {
        let len = match first & 3 {
            3 => return None, // up to the end of the file, never for a key
            size => 1 << size,
        };
        return Some((first >> 2 & 0xf, 1 + len, number(1, len)?));
    }
    let (head, len) = match number(1, 1)? {
        short @ 0..=191 => (2, short),
        192..=223 => (3, number(1, 2)? - (192 << 8) + 192),
        255 => (6, number(2, 4)?),
        _ => return None, // in parts, never for a key
    };
    Some((first & 0x3f, head, len))
}

/// dearmor decodes the blocks of a text file.
fn dearmor(text: &str) -> Result<Vec<u8>, &'static str> {
    let mut out = Vec::new();
    let mut blocks = text.split("-----BEGIN PGP ").skip(1).peekable();
    if blocks.peek().is_none() {
        return Err("not an OpenPGP key");
    }
    for block in blocks {
        if !block.starts_with("PUBLIC KEY BLOCK-----") {
            return Err("not read: it holds something other than public keys");
        }
        // Headers, an empty line, the key, "=" and a checksum.
        let lines = block.lines().skip(1).map(str::trim);
        let body = lines
            .skip_while(|l| l.contains(": "))
            .skip_while(|l| l.is_empty());
        let body: String = body.take_while(|l| !l.starts_with(['=', '-'])).collect();
        out.extend(STANDARD.decode(body).map_err(|_| "the key is not base64")?);
    }
    Ok(out)
}

pub fn encode(data: &[u8]) -> String {
    STANDARD.encode(data)
}

#[cfg(test)]
pub mod tests {
    use super::*;

    pub fn packet(tag: u8, body: &[u8]) -> Vec<u8> {
        [&[0xc0 | tag, body.len() as u8], body].concat()
    }

    #[test]
    fn only_the_key_and_its_name_are_kept() {
        let (key, name) = (packet(6, b"key"), packet(13, b"Debian"));
        // An old header with a length of two bytes.
        let old = [&[0x99, 0, 4][..], b"key2"].concat();
        let file = [
            &key[..],
            &name,
            &packet(2, b"signature"),
            &packet(13, b"other"),
            &packet(14, b"subkey"),
            &old,
        ]
        .concat();
        let want = vec![[key, name].concat(), old];
        assert_eq!(public_keys(&file), Ok(want.clone()));
        let armor = format!(
            "A comment\n-----BEGIN PGP PUBLIC KEY BLOCK-----\nVersion: 1\n\n{}\n=abcd\n-----END PGP PUBLIC KEY BLOCK-----\n",
            encode(&file)
        );
        assert_eq!(public_keys(armor.as_bytes()), Ok(want));
    }

    #[test]
    fn long_packets() {
        for (head, len) in [
            (vec![0xc6, 192, 0], 192),
            (vec![0xc6, 197, 1], 5 * 256 + 193),
            (vec![0xc6, 255, 0, 0, 1, 0], 256),
            (vec![0x9a, 0, 0, 1, 0], 256),
        ] {
            let file = [head, vec![7; len]].concat();
            assert_eq!(public_keys(&file), Ok(vec![file.clone()]), "{len}");
        }
    }

    #[test]
    fn a_private_key_is_never_kept() {
        for tag in SECRET_KEYS {
            let file = [packet(6, b"key"), packet(tag, b"secret")].concat();
            assert!(public_keys(&file).unwrap_err().contains("private"));
        }
        let text = "-----BEGIN PGP PRIVATE KEY BLOCK-----\n\nxsFN\n";
        assert!(public_keys(text.as_bytes()).is_err());
    }

    #[test]
    fn broken_files_are_errors() {
        for data in [
            &b"<html>"[..],
            b"",
            &[0xc6],
            &[0xc6, 5, 1],
            &[0xc6, 230, 1],
            &[0x9b, 1],
            &[0xc6, 255, 255, 255, 255, 255],
            b"\0\0\0\x20\x01\x01\0\0KBXf",
            b"-----BEGIN PGP PUBLIC KEY BLOCK-----\n\n!!\n",
        ] {
            assert!(public_keys(data).is_err(), "{data:?}");
        }
    }
}

//! Bounding and cleaning text that others wrote.

use serde::Serialize;
use sha2::{Digest, Sha256};

pub fn cut(s: &str, max: usize) -> (&str, bool) {
    if s.len() <= max {
        return (s, false);
    }
    let mut end = max;
    while !s.is_char_boundary(end) {
        end -= 1;
    }
    (&s[..end], true)
}

/// Characters that change how the text around them is shown: bidi
/// overrides and isolates, line and paragraph separators, zero-width
/// characters and the byte order mark.
fn is_deceptive(c: char) -> bool {
    matches!(c, '\u{200b}'..='\u{200f}' | '\u{2028}'..='\u{202e}' | '\u{2060}'..='\u{2069}' | '\u{feff}')
}

/// clean returns s in at most max bytes and whether it was cut. A tab
/// becomes a space, control and deceptive characters U+FFFD, so JSON
/// escapes at most double the size.
pub fn clean(s: &str, max: usize) -> (String, bool) {
    let (s, cut_input) = cut(s, max);
    let out: String = s
        .chars()
        .map(|c| match c {
            '\t' => ' ',
            c if c.is_control() || is_deceptive(c) => '\u{fffd}',
            c => c,
        })
        .collect();
    let (out, cut_output) = cut(&out, max);
    (out.to_string(), cut_input || cut_output)
}

pub fn json_len<T: Serialize>(v: &T) -> usize {
    serde_json::to_string(v).map(|s| s.len()).unwrap_or(0) + 1
}

/// digest is the first 16 bytes of the SHA-256 of the parts, in hex. Each
/// part is preceded by its length, so parts cannot run into each other.
pub fn digest(parts: &[&[u8]]) -> String {
    let mut h = Sha256::new();
    for p in parts {
        h.update((p.len() as u64).to_le_bytes());
        h.update(p);
    }
    h.finalize()[..16]
        .iter()
        .map(|b| format!("{b:02x}"))
        .collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    // Stored digests are compared with new ones: the value must stay.
    #[test]
    fn digest_has_a_known_value() {
        assert_eq!(
            digest(&[b"ssh", b"", b"root"]),
            "0cceb6171f52a5abbd4d7a6bdaafe58a"
        );
    }

    #[test]
    fn clean_strips_and_bounds() {
        assert_eq!(clean("a\u{0}\tb\u{1b}[2J", 100).0, "a\u{fffd} b\u{fffd}[2J");
        assert_eq!(clean("x\u{202e}y\u{2028}", 100).0, "x\u{fffd}y\u{fffd}");
        assert_eq!(clean("éééé", 5), ("éé".to_string(), true));
        assert_eq!(clean("ok", 2), ("ok".to_string(), false));
        // U+FFFD is longer than what it replaces; still within max.
        assert_eq!(
            clean("\u{1}\u{1}\u{1}\u{1}", 4),
            ("\u{fffd}".to_string(), true)
        );
    }

    #[test]
    fn digest_keeps_parts_apart() {
        assert_eq!(digest(&[b"a"]).len(), 32);
        assert_ne!(digest(&[b"ab", b"c"]), digest(&[b"a", b"bc"]));
    }
}

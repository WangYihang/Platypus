//! Bounding and cleaning text that comes from files or commands.

use serde::Serialize;

/// In PEM headers, and the start of an OpenSSH private key's body.
const PRIVATE_MARKERS: &[&str] = &["PRIVATE KEY", "b3BlbnNzaC1rZXkt"];
pub const REDACTED: &str = "[redacted]";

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

/// The mark some programs of Windows put before UTF-8.
pub const BOM: &[u8] = b"\xef\xbb\xbf";

/// decode reads text in UTF-8, or in UTF-16 when it starts with that mark, as
/// Windows PowerShell and Notepad write it.
pub fn decode(data: &[u8]) -> String {
    let utf16 = |rest: &[u8], unit: fn([u8; 2]) -> u16| {
        let units: Vec<u16> = rest.chunks_exact(2).map(|c| unit([c[0], c[1]])).collect();
        String::from_utf16_lossy(&units)
    };
    match data {
        [0xff, 0xfe, rest @ ..] => utf16(rest, u16::from_le_bytes),
        [0xfe, 0xff, rest @ ..] => utf16(rest, u16::from_be_bytes),
        _ => decode_lossy(data.strip_prefix(BOM).unwrap_or(data)),
    }
}

/// decode_lossy puts U+FFFD for each byte that is not UTF-8, as the agent
/// does. (String::from_utf8_lossy puts one for several.)
pub fn decode_lossy(data: &[u8]) -> String {
    let mut out = String::with_capacity(data.len());
    for chunk in data.utf8_chunks() {
        out.push_str(chunk.valid());
        out.extend(chunk.invalid().iter().map(|_| '\u{fffd}'));
    }
    out
}

/// Clean turns untrusted text into output: a tab becomes a space and other
/// control characters U+FFFD (so JSON escapes at most double its size), text that looks
/// like a pasted private key is redacted, and each value and the sum of
/// all of them are bounded. truncated is set when anything was cut.
pub struct Clean {
    left: usize,
    pub truncated: bool,
}

impl Clean {
    pub fn new(total: usize) -> Self {
        Clean {
            left: total,
            truncated: false,
        }
    }

    pub fn text(&mut self, s: &str, max: usize) -> String {
        if PRIVATE_MARKERS.iter().any(|m| s.contains(m)) {
            return REDACTED.to_string();
        }
        let (s, cut_input) = cut(s, max.min(self.left));
        let out: String = s
            .chars()
            .map(|c| match c {
                '\t' => ' ',
                c if c.is_control() => '\u{fffd}',
                c => c,
            })
            .collect();
        let (out, cut_output) = cut(&out, max.min(self.left));
        self.truncated |= cut_input || cut_output;
        self.left -= out.len();
        out.to_string()
    }
}

const CUT_MARK: &str = "...[cut]";

/// clean is Clean for one value that has no flag of its own: when it is
/// cut, it ends in "...[cut]".
pub fn clean(s: &str, max: usize) -> String {
    let mut c = Clean::new(max);
    let out = c.text(s, max);
    match c.truncated {
        true => format!(
            "{}{CUT_MARK}",
            cut(&out, max.saturating_sub(CUT_MARK.len())).0
        ),
        false => out,
    }
}

/// holds_private_key says whether a file that should be a configuration
/// has a PEM private key in it; such a file is not parsed.
pub fn holds_private_key(data: &[u8]) -> bool {
    let marker = b"PRIVATE KEY-----";
    data.windows(marker.len()).any(|w| w == marker)
}

pub const MAX_PATH: usize = 1024;

#[derive(Serialize, Clone, Debug, PartialEq)]
pub struct Warning {
    pub code: &'static str,
    pub path: String,
    /// 1-based line in path, 0 when the warning is about all of it.
    pub line: usize,
    pub message: String,
}

impl Warning {
    pub fn new(code: &'static str, path: &str, line: usize, message: &str) -> Self {
        Warning {
            code,
            path: clean(path, MAX_PATH),
            line,
            message: clean(message, 240),
        }
    }
}

pub fn json_len<T: Serialize>(v: &T) -> usize {
    serde_json::to_string(v).map(|s| s.len()).unwrap_or(0) + 1
}

/// Line numbers folded into ranges, for one warning about many lines.
#[derive(Default)]
pub struct LineSet {
    count: usize,
    ranges: Vec<(usize, usize)>,
}

impl LineSet {
    pub fn add(&mut self, line: usize) {
        self.count += 1;
        match self.ranges.last_mut() {
            Some((_, last)) if *last + 1 == line => *last = line,
            _ => self.ranges.push((line, line)),
        }
    }

    /// warn adds a warning, if there are any lines. The numbers go last,
    /// as many as fit; the count is always that of all of them.
    pub fn warn(&self, code: &'static str, path: &str, what: &str, notes: &mut Vec<Warning>) {
        let Some((first, _)) = self.ranges.first() else {
            return;
        };
        let mut msg = format!("{} {what}: line ", self.count);
        for (i, (from, to)) in self.ranges.iter().enumerate() {
            if msg.len() > 200 {
                msg.push_str(", ...");
                break;
            }
            let sep = if i == 0 { "" } else { ", " };
            msg += &match from == to {
                true => format!("{sep}{from}"),
                false => format!("{sep}{from}-{to}"),
            };
        }
        notes.push(Warning::new(code, path, *first, &msg));
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn clean_bounds_and_redacts() {
        let mut c = Clean::new(10);
        assert_eq!(c.text("a\u{0}\t", 100), "a\u{fffd} ");
        assert!(!c.truncated);
        assert_eq!(c.text("éééé", 100), "éé");
        assert!(c.truncated);
        assert_eq!(clean("x -----BEGIN RSA PRIVATE KEY----- y", 100), REDACTED);
    }

    #[test]
    fn decode_knows_marks_and_replaces_each_byte() {
        assert_eq!(decode(b"\xff\xfe\xe9\x00a\x00"), "éa");
        assert_eq!(decode(b"\xfe\xff\x00\xe9"), "é");
        assert_eq!(decode(b"\xef\xbb\xbfa"), "a");
        assert_eq!(decode(b"a\xe6\x97b\xe6"), "a\u{fffd}\u{fffd}b\u{fffd}");
    }

    #[test]
    fn clean_marks_a_cut() {
        assert_eq!(clean("123456789012", 12), "123456789012");
        assert_eq!(clean("1234567890123", 12), "1234...[cut]");
    }
}

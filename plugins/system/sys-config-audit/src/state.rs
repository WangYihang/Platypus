// Round state in host_kv (#404 / #405).
//
// The continuation token is small: "r<round>s<seq>". The state it
// resumes is JSON, split into chunks below the host's 256 KiB value
// limit:
//
//   cfgaudit.round            last round number handed out
//   cfgaudit.<slot>.meta      {"token": "...", "chunks": N, "len": L}
//   cfgaudit.<slot>.<i>       chunk i of the state JSON
//
// slot is "a" or "b" by the parity of seq. Writing the state for token
// s<n+1> never touches the slot holding s<n>, so if the server re-runs
// a segment (it does after a restart) the older token still resumes.
// Only two slots exist, so the store stays bounded however many rounds
// run; a token whose slot has been reused no longer matches the meta
// and starts a new round.
//
// The state holds leak rows (already redacted) and the walk queue,
// never raw file contents.

use crate::host::Host;
use serde::{Deserialize, Serialize};

const PREFIX: &str = "cfgaudit";
pub const CHUNK_BYTES: usize = 192 * 1024;
pub const MAX_CHUNKS: usize = 64;

#[derive(Serialize, Deserialize)]
struct Meta {
    token: String,
    chunks: usize,
    len: usize,
}

pub fn make_token(round: u64, seq: u64) -> String {
    format!("r{round}s{seq}")
}

pub fn parse_token(t: &str) -> Option<(u64, u64)> {
    let rest = t.strip_prefix('r')?;
    let (r, s) = rest.split_once('s')?;
    Some((r.parse().ok()?, s.parse().ok()?))
}

fn slot(seq: u64) -> &'static str {
    if seq % 2 == 0 {
        "a"
    } else {
        "b"
    }
}

/// next_round hands out a fresh round number.
pub fn next_round(h: &mut dyn Host) -> Result<u64, String> {
    let key = format!("{PREFIX}.round");
    let cur: u64 = h.kv_get(&key)?.and_then(|s| s.trim().parse().ok()).unwrap_or(0);
    let next = cur.wrapping_add(1);
    h.kv_put(&key, &next.to_string())?;
    Ok(next)
}

/// split_chunks cuts s into pieces of at most max bytes, on UTF-8
/// boundaries.
pub fn split_chunks(s: &str, max: usize) -> Vec<&str> {
    let mut out = Vec::new();
    let mut rest = s;
    while !rest.is_empty() {
        let mut end = max.min(rest.len());
        while !rest.is_char_boundary(end) {
            end -= 1;
        }
        out.push(&rest[..end]);
        rest = &rest[end..];
    }
    out
}

/// save stores body as the state resumed by token.
pub fn save(h: &mut dyn Host, token: &str, body: &str) -> Result<(), String> {
    let (_, seq) = parse_token(token).ok_or("bad token")?;
    let s = slot(seq);
    let chunks = split_chunks(body, CHUNK_BYTES);
    if chunks.len() > MAX_CHUNKS {
        return Err(format!("resume state too large ({} bytes)", body.len()));
    }
    for (i, c) in chunks.iter().enumerate() {
        h.kv_put(&format!("{PREFIX}.{s}.{i}"), c)?;
    }
    let meta = serde_json::to_string(&Meta { token: token.to_string(), chunks: chunks.len(), len: body.len() })
        .map_err(|e| e.to_string())?;
    h.kv_put(&format!("{PREFIX}.{s}.meta"), &meta)
}

/// load returns the state saved for token, or None when there is none
/// (never saved, slot reused, or damaged).
pub fn load(h: &mut dyn Host, token: &str) -> Result<Option<String>, String> {
    let (_, seq) = match parse_token(token) {
        Some(v) => v,
        None => return Ok(None),
    };
    let s = slot(seq);
    let meta: Meta = match h.kv_get(&format!("{PREFIX}.{s}.meta"))? {
        Some(m) => match serde_json::from_str(&m) {
            Ok(m) => m,
            Err(_) => return Ok(None),
        },
        None => return Ok(None),
    };
    if meta.token != token || meta.chunks > MAX_CHUNKS {
        return Ok(None);
    }
    let mut body = String::with_capacity(meta.len);
    for i in 0..meta.chunks {
        match h.kv_get(&format!("{PREFIX}.{s}.{i}"))? {
            Some(c) => body.push_str(&c),
            None => return Ok(None),
        }
    }
    if body.len() != meta.len {
        return Ok(None);
    }
    Ok(Some(body))
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::host::fake::FakeHost;

    #[test]
    fn token_roundtrip() {
        assert_eq!(parse_token(&make_token(7, 12)), Some((7, 12)));
        assert_eq!(parse_token("garbage"), None);
        assert_eq!(parse_token(""), None);
    }

    #[test]
    fn chunks_respect_utf8() {
        let s = "aé".repeat(10);
        for max in 1..6 {
            let parts = split_chunks(&s, max.max(2));
            assert_eq!(parts.concat(), s);
            assert!(parts.iter().all(|p| p.len() <= max.max(2)));
        }
    }

    #[test]
    fn save_load_and_slot_alternation() {
        let mut h = FakeHost::new();
        let big = "x".repeat(CHUNK_BYTES * 2 + 17);
        save(&mut h, "r1s1", &big).unwrap();
        assert_eq!(load(&mut h, "r1s1").unwrap().as_deref(), Some(big.as_str()));
        save(&mut h, "r1s2", "second").unwrap();
        // s1 still resumable (other slot): a re-run segment works.
        assert_eq!(load(&mut h, "r1s1").unwrap().as_deref(), Some(big.as_str()));
        assert_eq!(load(&mut h, "r1s2").unwrap().as_deref(), Some("second"));
        // s3 reuses s1's slot: s1 is gone, never mixed up.
        save(&mut h, "r1s3", "third").unwrap();
        assert_eq!(load(&mut h, "r1s1").unwrap(), None);
        assert_eq!(load(&mut h, "r9s4").unwrap(), None);
        assert_eq!(load(&mut h, "nonsense").unwrap(), None);
    }

    #[test]
    fn rounds_increase() {
        let mut h = FakeHost::new();
        assert_eq!(next_round(&mut h).unwrap(), 1);
        assert_eq!(next_round(&mut h).unwrap(), 2);
    }
}

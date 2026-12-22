//! The agent's path patterns: `*` and `?` stay within a path component,
//! `**` crosses them.

pub fn matches(pattern: &str, path: &str) -> bool {
    rec(pattern.as_bytes(), path.as_bytes())
}

fn rec(pattern: &[u8], path: &[u8]) -> bool {
    match pattern {
        [] => path.is_empty(),
        [b'*', b'*', rest @ ..] => (0..=path.len()).any(|i| rec(rest, &path[i..])),
        [b'*', rest @ ..] => {
            let end = path.iter().position(|c| *c == b'/').unwrap_or(path.len());
            (0..=end).any(|i| rec(rest, &path[i..]))
        }
        [b'?', rest @ ..] => path.first().is_some_and(|c| *c != b'/') && rec(rest, &path[1..]),
        [c, rest @ ..] => path.first() == Some(c) && rec(rest, &path[1..]),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn stars_and_components() {
        for (pattern, path, want) in [
            ("/**/.aws", "/home/ann/.aws", true),
            ("/**/.aws", "/home/ann/.aws/credentials", false),
            ("/hom?", "/home", true),
            ("/hom?", "/home/ann", false),
            ("/a/*.key", "/a/x.key", true),
            ("/a/*.key", "/a/b/x.key", false),
            ("privkey*.pem", "privkey12.pem", true),
            ("", "", true),
            ("?", "", false),
        ] {
            assert_eq!(matches(pattern, path), want, "{pattern} {path}");
        }
    }
}

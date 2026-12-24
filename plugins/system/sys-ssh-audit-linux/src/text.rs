//! Bounding and cleaning text that comes from files or commands.

pub use collector::text::*;

/// clean_message is clean for a command's error output, which can quote
/// a line of a file: long unbroken words other than paths are dropped,
/// so a key body cannot get through.
pub fn clean_message(s: &str, max: usize) -> String {
    let words: Vec<&str> = s
        .split_whitespace()
        .map(|w| {
            let path = w.trim_start_matches(['"', '\'']).starts_with('/');
            if w.len() >= 32 && !path {
                REDACTED
            } else {
                w
            }
        })
        .collect();
    clean(&words.join(" "), max)
}

/// redact_env keeps the names of a NAME=value word and redacts the value.
pub fn redact_env(word: &str) -> String {
    match word.split_once('=') {
        Some((name, _)) => format!("{name}={REDACTED}"),
        None => REDACTED.to_string(),
    }
}

/// Split a directive line into its lower-cased keyword and the rest,
/// as OpenSSH does: separated by blanks and at most one '='.
pub fn split_keyword(line: &str) -> Option<(String, &str)> {
    let line = line.trim_matches([' ', '\t', '\r', '\n', '\u{c}']);
    if line.is_empty() || line.starts_with('#') {
        return None;
    }
    let end = line.find([' ', '\t', '=', '"']).unwrap_or(line.len());
    let (word, rest) = line.split_at(end);
    let rest = rest.trim_start_matches([' ', '\t']);
    let rest = rest.strip_prefix('=').unwrap_or(rest);
    Some((
        word.to_ascii_lowercase(),
        rest.trim_start_matches([' ', '\t']),
    ))
}

/// split_args is OpenSSH's argv_split with comments: words separated by
/// blanks, single or double quotes, backslash escapes, and '#' at the
/// start of a word ends the line. None when a quote is not closed.
pub fn split_args(s: &str) -> Option<Vec<String>> {
    let mut args = Vec::new();
    let mut chars = s.chars().peekable();
    loop {
        while chars.next_if(|c| matches!(c, ' ' | '\t')).is_some() {}
        match chars.peek() {
            None | Some('#') => return Some(args),
            Some(_) => args.push(next_word(&mut chars)?),
        }
    }
}

fn next_word(chars: &mut std::iter::Peekable<std::str::Chars>) -> Option<String> {
    let mut word = String::new();
    let mut quote: Option<char> = None;
    while let Some(&c) = chars.peek() {
        if quote.is_none() && matches!(c, ' ' | '\t') {
            break;
        }
        chars.next();
        match (c, quote) {
            ('\\', _) => {
                let escaped = chars
                    .next_if(|n| matches!(n, '"' | '\'' | '\\') || quote.is_none() && *n == ' ');
                word.push(escaped.unwrap_or('\\'));
            }
            (c, Some(q)) if c == q => quote = None,
            ('"' | '\'', None) => quote = Some(c),
            _ => word.push(c),
        }
    }
    quote.is_none().then_some(word)
}

/// glob_match is fnmatch for one path component or an OpenSSH pattern:
/// '*', '?' and, when brackets is set, "[a-z]" / "[!a-z]".
pub fn glob_match(pattern: &str, value: &str, brackets: bool) -> bool {
    let p: Vec<char> = pattern.chars().collect();
    let v: Vec<char> = value.chars().collect();
    let (mut pi, mut vi) = (0, 0);
    let mut star: Option<(usize, usize)> = None;
    while vi < v.len() {
        if p.get(pi) == Some(&'*') {
            star = Some((pi, vi));
            pi += 1;
        } else if let Some(next) = match_one(&p, pi, v[vi], brackets) {
            pi = next;
            vi += 1;
        } else if let Some((sp, sv)) = star {
            star = Some((sp, sv + 1));
            pi = sp + 1;
            vi = sv + 1;
        } else {
            return false;
        }
    }
    p[pi..].iter().all(|c| *c == '*')
}

/// match_one matches one character against the pattern at pi and returns
/// the position after what it consumed.
fn match_one(p: &[char], pi: usize, c: char, brackets: bool) -> Option<usize> {
    match *p.get(pi)? {
        '?' => Some(pi + 1),
        '[' if brackets => match_class(p, pi, c),
        '\\' if brackets && pi + 1 < p.len() => (p[pi + 1] == c).then_some(pi + 2),
        lit => (lit == c).then_some(pi + 1),
    }
}

fn match_class(p: &[char], pi: usize, c: char) -> Option<usize> {
    let negate = matches!(p.get(pi + 1), Some('!' | '^'));
    let start = pi + 1 + negate as usize;
    // A ']' right after the opening is a literal.
    let Some(len) = p.iter().skip(start + 1).position(|x| *x == ']') else {
        return (c == '[').then_some(pi + 1);
    };
    let end = start + 1 + len;
    let mut hit = false;
    let mut i = start;
    while i < end {
        if i + 2 < end && p[i + 1] == '-' {
            hit |= p[i] <= c && c <= p[i + 2];
            i += 3;
        } else {
            hit |= p[i] == c;
            i += 1;
        }
    }
    (hit != negate).then_some(end + 1)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn clean_message_redacts() {
        let body = "bad option: b3BlbnNzaC1rZXktdjEAAAAABG5vbmUAAAAEbm9uZQ on line 3 of /etc/ssh/sshd_config.d/long-name.conf";
        assert_eq!(
            clean_message(body, 240),
            "bad option: [redacted] on line 3 of /etc/ssh/sshd_config.d/long-name.conf"
        );
    }

    #[test]
    fn keywords_and_args() {
        let kw = |s| split_keyword(s).map(|(k, r)| (k, r.to_string()));
        assert_eq!(
            kw("  PermitRootLogin = no\r"),
            Some(("permitrootlogin".into(), "no".into()))
        );
        assert_eq!(kw("Port=22"), Some(("port".into(), "22".into())));
        assert_eq!(
            kw("AllowUsers\t a b"),
            Some(("allowusers".into(), "a b".into()))
        );
        assert_eq!(kw("# x"), None);
        assert_eq!(kw("\t"), None);
        let args = |s| split_args(s);
        assert_eq!(
            args(r#"a "b c" 'd' e\ f # rest"#).unwrap(),
            ["a", "b c", "d", "e f"]
        );
        assert_eq!(args(r#"a#b "x\"y""#).unwrap(), ["a#b", "x\"y"]);
        assert_eq!(args(r#"a "b"#), None);
        assert_eq!(args("").unwrap(), Vec::<String>::new());
    }

    #[test]
    fn globs() {
        assert!(glob_match("*.conf", "50-a.conf", true));
        assert!(!glob_match("*.conf", "a.conf.bak", true));
        assert!(glob_match("[0-9]?-*", "50-x", true));
        assert!(!glob_match("[!0-9]*", "50-x", true));
        assert!(glob_match("a[", "a[", true));
        assert!(glob_match("[]]", "]", true));
        assert!(!glob_match("a", "", true));
        assert!(!glob_match(&"*a".repeat(50), &"a".repeat(49), true));
    }
}

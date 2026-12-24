//! Commands for a POSIX shell that a plugin shows to people, with a path of
//! the host in them.

/// Ends a remedy whose command does not have the path in it.
pub const NOT_SHOWN: &str = "The name of the file or directory has control characters, so `<path>` stands for it here. Type the command yourself and let the shell complete the name with Tab.";

/// remedy puts path into text for each {path}, as one word of the shell.
pub fn remedy(text: &str, path: &str) -> String {
    match word(path) {
        Some(word) => text.replace("{path}", &word),
        None => format!("{} {NOT_SHOWN}", text.replace("{path}", "<path>")),
    }
}

/// word is s as one word of the shell, without quotes if it needs none. None
/// with a control character: a terminal takes some for keys, also in quotes.
fn word(s: &str) -> Option<String> {
    let plain = |c: char| c.is_ascii_alphanumeric() || "/._+:@-".contains(c);
    if s.contains(char::is_control) {
        None
    } else if !s.is_empty() && s.chars().all(plain) {
        Some(s.into())
    } else {
        Some(format!("'{}'", s.replace('\'', r"'\''")))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn paths_are_one_word() {
        for (path, want) in [
            ("/home/a/.ssh/id_rsa-2", "chmod 600 /home/a/.ssh/id_rsa-2."),
            ("/srv/my app", "chmod 600 '/srv/my app'."),
            ("/srv/a;id $(id) `id`", "chmod 600 '/srv/a;id $(id) `id`'."),
            ("/srv/it's {path}", r"chmod 600 '/srv/it'\''s {path}'."),
        ] {
            assert_eq!(remedy("chmod 600 {path}.", path), want);
        }
    }

    #[test]
    fn control_characters_are_not_shown() {
        for c in ['\n', '\r', '\u{15}', '\u{7f}', '\u{9b}'] {
            let got = remedy("chmod 600 {path}.", &format!("/srv/a{c}id"));
            assert_eq!(got, format!("chmod 600 <path>. {NOT_SHOWN}"));
        }
    }
}

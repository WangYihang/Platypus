//! Remote URLs without what gives access.

const TOKENS: &[&str] = &["ghp_", "gho_", "ghs_", "github_pat_", "glpat-", "ATBB"];
const HIDDEN: &str = "[hidden]";

/// strip returns a URL to show, and whether a credential was removed.
pub fn strip(url: &str) -> (String, bool) {
    if let Some((scheme, rest)) = url.split_once("://") {
        return absolute(scheme, rest);
    }
    let first = url.split('/').next().unwrap_or_default();
    // A helper such as ext:: is followed by a command.
    if let Some((helper, _)) = first.split_once("::") {
        return (format!("{helper}::{HIDDEN}"), false);
    }
    // user@host:path
    if let Some((user, _)) = first.rsplit_once('@') {
        let rest = &url[user.len()..];
        if let Some((name, _)) = user.split_once(':') {
            return (format!("{name}{rest}"), true);
        }
    }
    (url.to_string(), false)
}

fn absolute(scheme: &str, rest: &str) -> (String, bool) {
    let (kept, extra) = match rest.find(['?', '#']) {
        Some(at) => rest.split_at(at),
        None => (rest, ""),
    };
    let mut secret = extra.contains('=');
    let (authority, path) = match kept.find('/') {
        Some(at) => kept.split_at(at),
        None => (kept, ""),
    };
    let (user, host) = match authority.rsplit_once('@') {
        Some((user, host)) => (user, host),
        None => ("", authority),
    };
    // A password with a "/", "?" or "#" in it moves the end of the host.
    let port = host.rsplit(']').next().and_then(|h| h.split_once(':'));
    if port.is_some_and(|(_, p)| !p.bytes().all(|c| c.is_ascii_digit())) {
        return (format!("{scheme}://{HIDDEN}"), true);
    }
    let (name, password) = user.split_once(':').unwrap_or((user, ""));
    secret |= !password.is_empty() || is_token(name);
    // Over http the name can be the token; for ssh it is an account.
    let name = match scheme.contains("ssh") && !name.is_empty() && !is_token(name) {
        true => format!("{name}@"),
        false => String::new(),
    };
    (format!("{scheme}://{name}{host}{path}"), secret)
}

fn is_token(name: &str) -> bool {
    name.len() >= 20 || TOKENS.iter().any(|t| name.starts_with(t))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn urls_lose_their_credentials() {
        for (url, want, secret) in [
            (
                "https://github.com/a/b.git",
                "https://github.com/a/b.git",
                false,
            ),
            (
                "https://ann@bitbucket.org/a/b",
                "https://bitbucket.org/a/b",
                false,
            ),
            ("https://ann:pw@h:8443/a/@b", "https://h:8443/a/@b", true),
            ("https://ann:p@w@h/a", "https://h/a", true),
            ("https://ghp_x@github.com/a", "https://github.com/a", true),
            ("https://0123456789abcdef0123@h/a", "https://h/a", true),
            ("https://h/a?private_token=x", "https://h/a", true),
            ("https://ann:p/w@h/a", "https://[hidden]", true),
            ("https://ann:p#w@h/a", "https://[hidden]", true),
            ("https://ann:p?w@h/a", "https://[hidden]", true),
            ("https://[::1]:80/a", "https://[::1]:80/a", false),
            ("ssh://git@h:22/a", "ssh://git@h:22/a", false),
            ("ssh://git:pw@h/a", "ssh://git@h/a", true),
            ("git@github.com:a/b.git", "git@github.com:a/b.git", false),
            ("git:pw@h:a/b", "git@h:a/b", true),
            ("ext::sh -c 'x --token y'", "ext::[hidden]", false),
            ("/srv/git/a:b@c.git", "/srv/git/a:b@c.git", false),
            ("../b.git", "../b.git", false),
            ("", "", false),
        ] {
            assert_eq!(strip(url), (want.to_string(), secret), "{url}");
        }
    }
}

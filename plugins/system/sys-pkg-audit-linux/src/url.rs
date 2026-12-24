//! Repository addresses without their secrets.

const HIDDEN: &str = "***";

/// clean leaves out a user and password, the query and the fragment, and
/// path segments that are tokens; the second value says that there was a
/// login. A password with a / in it makes the address ambiguous: then
/// everything before the last @ goes, or all of it.
pub fn clean(raw: &str) -> (String, bool) {
    let raw = raw.trim();
    let end = raw.find(['?', '#']).unwrap_or(raw.len());
    let (address, query) = raw.split_at(end);
    // zypper has the name of a file with the login there.
    let mut login = query.contains("credentials=");
    let (scheme, rest) = match address.split_once("://") {
        Some((scheme, rest)) => (format!("{scheme}://"), rest),
        None => (String::new(), address),
    };
    // Not in a file name such as /srv/@repo, which has no authority.
    let in_path = rest.starts_with('/') || scheme.is_empty() && !rest.contains(':');
    let rest = match rest.rsplit_once('@') {
        Some((_, host)) if !in_path => {
            login = true;
            host
        }
        _ => rest,
    };
    if !scheme.is_empty() && !has_port(rest.split('/').next().unwrap_or_default()) {
        return (scheme + HIDDEN, true);
    }
    let segment = |s| {
        if is_token(s) {
            HIDDEN
        } else {
            s
        }
    };
    let path: Vec<&str> = rest.split('/').map(segment).collect();
    login |= path.contains(&HIDDEN);
    (scheme + &path.join("/"), login)
}

/// has_port says whether what follows the host can be a port, or nothing does.
/// Otherwise it is the start of a password.
fn has_port(host: &str) -> bool {
    let after = host.rsplit(']').next().unwrap_or_default();
    let port = after.split_once(':').map_or("", |(_, p)| p);
    port.starts_with('$') || port.bytes().all(|b| b.is_ascii_digit())
}

/// is_token is for services that put the key of a customer in the path, such
/// as https://packagecloud.io/priv/<48 hex digits>/. The query and the user
/// are gone already.
fn is_token(segment: &str) -> bool {
    segment.len() >= 32 && segment.bytes().all(|b| b.is_ascii_hexdigit() || b == b'-')
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn secrets_go() {
        for (raw, want, login) in [
            (
                "http://deb.debian.org/debian",
                "http://deb.debian.org/debian",
                false,
            ),
            (
                "https://u:p@example.com:8443/deb",
                "https://example.com:8443/deb",
                true,
            ),
            (
                "https://token@example.com/deb",
                "https://example.com/deb",
                true,
            ),
            (
                "https://u:p@ss@example.com/deb",
                "https://example.com/deb",
                true,
            ),
            ("https://u:p/a?s@example.com/deb", "https://***", true),
            (
                "https://u:p/ss@example.com/deb",
                "https://example.com/deb",
                true,
            ),
            ("https://e.com/m?repo=a&token=s#x", "https://e.com/m", false),
            (
                "https://e.com/$releasever/?credentials=scc",
                "https://e.com/$releasever/",
                true,
            ),
            (
                "https://packagecloud.io/priv/0123456789abcdef0123456789abcdef0123456789abcdef/x/",
                "https://packagecloud.io/priv/***/x/",
                true,
            ),
            ("https://u:p", "https://***", true),
            ("http://[::1]:80/deb", "http://[::1]:80/deb", false),
            ("http://e.com:$port/deb", "http://e.com:$port/deb", false),
            ("file:///srv/@repo", "file:///srv/@repo", false),
            ("/srv/@repo", "/srv/@repo", false),
            (
                "mirror+http://u:p@e.com/list",
                "mirror+http://e.com/list",
                true,
            ),
            ("u:p@e.com/list", "e.com/list", true),
            ("cdrom:[Debian 12]/", "cdrom:[Debian 12]/", false),
        ] {
            assert_eq!(clean(raw), (want.to_string(), login), "{raw}");
        }
    }
}

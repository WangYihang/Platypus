//! Who can get at a file, from its mode and those of the directories above.

use collector::accounts::Accounts;
use collector::host::Stat;
use std::collections::BTreeMap;

pub const READABLE_BY_EVERYONE: &str = "readable_by_everyone";
pub const WRITABLE_BY_EVERYONE: &str = "writable_by_everyone";
pub const OWNED_BY_OTHER: &str = "owned_by_other";
pub const READABLE_BY_GROUP: &str = "readable_by_group";
pub const WRITABLE_BY_GROUP: &str = "writable_by_group";
pub const OWNER_HAS_NO_ACCOUNT: &str = "owner_has_no_account";
pub const PROTECTED_BY_DIRECTORY_ONLY: &str = "protected_by_directory_only";

/// The directories above a file that could be looked at, from the top.
#[derive(Clone, Default)]
pub struct Dirs {
    pub known: Vec<(String, Stat)>,
    /// One of them is outside the plugin's scope.
    pub unknown: bool,
}

impl Dirs {
    pub fn with(&self, path: &str, st: &Stat) -> Self {
        let mut out = self.clone();
        out.known.push((path.to_string(), st.clone()));
        out
    }

    /// closed_by is the first directory that lets no other user in.
    fn closed_by(&self) -> Option<&str> {
        let mut closed = self.known.iter().filter(|(_, st)| st.mode & 0o001 == 0);
        closed.next().map(|(path, _)| path.as_str())
    }

    fn lets_group_in(&self, gid: Option<u32>) -> bool {
        let lets_in = |st: &Stat| st.mode & 0o001 != 0 || (st.gid == gid && st.mode & 0o010 != 0);
        self.known.iter().all(|(_, st)| lets_in(st))
    }

    /// replaceable: whoever may write to a directory can put another file in
    /// the place of this one, unless it has the sticky bit.
    fn replaceable(&self) -> bool {
        self.known.iter().any(|(_, st)| st.mode & 0o1002 == 0o002)
    }
}

/// The users and groups of the host.
pub struct Ids {
    /// By uid, the name and the group of the account.
    accounts: BTreeMap<u32, (String, Option<u32>)>,
    /// How many accounts have a group as their own.
    groups: BTreeMap<u32, usize>,
}

impl Ids {
    pub fn new(accounts: &Accounts) -> Self {
        let mut out = Ids {
            accounts: BTreeMap::new(),
            groups: BTreeMap::new(),
        };
        for a in accounts.by_name.values() {
            if let Some(uid) = a.uid {
                let account = || (a.user.clone(), a.gid);
                out.accounts.entry(uid).or_insert_with(account);
            }
            if let Some(gid) = a.gid {
                *out.groups.entry(gid).or_default() += 1;
            }
        }
        out
    }

    pub fn name(&self, uid: Option<u32>) -> String {
        self.account(uid)
            .map(|(name, _)| name.clone())
            .unwrap_or_default()
    }

    fn account(&self, uid: Option<u32>) -> Option<&(String, Option<u32>)> {
        self.accounts.get(&uid?)
    }

    /// other_group: people besides root and the owner may be in the group.
    /// Some systems give every user the same one.
    fn other_group(&self, st: &Stat, owner: Owner) -> bool {
        let of_owner = self.account(st.uid).and_then(|(_, gid)| *gid);
        match st.gid {
            None | Some(0) => false,
            gid if gid != owner.gid && gid != of_owner => true,
            Some(id) => self.groups.get(&id).is_some_and(|n| *n > 1),
        }
    }
}

/// Whose file it should be; both None where any account may be right.
#[derive(Clone, Copy, Default)]
pub struct Owner {
    pub uid: Option<u32>,
    pub gid: Option<u32>,
}

/// check returns the flags of a file, and the directory that protects it.
pub fn check(st: &Stat, dirs: &Dirs, owner: Owner, ids: &Ids) -> (Vec<&'static str>, String) {
    let closed_by = dirs.closed_by();
    let mut flags = Vec::new();
    match closed_by {
        None if st.mode & 0o004 != 0 => flags.push(READABLE_BY_EVERYONE),
        Some(_) if st.mode & 0o006 != 0 => flags.push(PROTECTED_BY_DIRECTORY_ONLY),
        _ => {}
    }
    if closed_by.is_none() && (st.mode & 0o002 != 0 || dirs.replaceable()) {
        flags.push(WRITABLE_BY_EVERYONE);
    }
    if let Some(uid) = st.uid.filter(|uid| *uid != 0 && st.uid != owner.uid) {
        if ids.account(Some(uid)).is_none() {
            flags.push(OWNER_HAS_NO_ACCOUNT);
        } else if owner.uid.is_some() {
            flags.push(OWNED_BY_OTHER);
        }
    }
    if ids.other_group(st, owner) && dirs.lets_group_in(st.gid) {
        if st.mode & 0o040 != 0 && !flags.contains(&READABLE_BY_EVERYONE) {
            flags.push(READABLE_BY_GROUP);
        }
        if st.mode & 0o020 != 0 && !flags.contains(&WRITABLE_BY_EVERYONE) {
            flags.push(WRITABLE_BY_GROUP);
        }
    }
    (flags, closed_by.unwrap_or_default().to_string())
}

#[cfg(test)]
mod tests {
    use super::*;
    use collector::accounts::parse_passwd;

    fn st(mode: u32, uid: u32, gid: u32) -> Stat {
        Stat {
            mode,
            uid: Some(uid),
            gid: Some(gid),
            ..Default::default()
        }
    }

    #[test]
    fn who_can_get_at_it() {
        let ids = Ids::new(&parse_passwd(
            "root:x:0:0::/root:/bin/sh\nann:x:7:7::/home/ann:/bin/sh\nbob:x:8:100::/home/bob:/bin/sh\ncat:x:9:100::/home/cat:/bin/sh\n",
        ));
        let ann = Owner {
            uid: Some(7),
            gid: Some(7),
        };
        let bob = Owner {
            uid: Some(8),
            gid: Some(100),
        };
        let system = Owner::default();
        let open = st(0o755, 7, 7);
        for (file, dir, owner, want) in [
            (st(0o600, 7, 7), &open, ann, &[] as &[&str]),
            (st(0o640, 7, 7), &open, ann, &[]),
            (st(0o640, 7, 0), &open, ann, &[]),
            (st(0o644, 7, 7), &open, ann, &[READABLE_BY_EVERYONE]),
            (
                st(0o666, 7, 7),
                &open,
                ann,
                &[READABLE_BY_EVERYONE, WRITABLE_BY_EVERYONE],
            ),
            (
                st(0o666, 7, 7),
                &st(0o750, 7, 7),
                ann,
                &[PROTECTED_BY_DIRECTORY_ONLY],
            ),
            // A closed directory keeps a group out unless it is its own.
            (st(0o660, 7, 50), &st(0o700, 7, 7), ann, &[]),
            (
                st(0o660, 7, 50),
                &st(0o710, 7, 50),
                ann,
                &[READABLE_BY_GROUP, WRITABLE_BY_GROUP],
            ),
            // Everybody's group is not one's own.
            (st(0o640, 8, 100), &open, bob, &[READABLE_BY_GROUP]),
            (
                st(0o600, 7, 7),
                &st(0o777, 7, 7),
                ann,
                &[WRITABLE_BY_EVERYONE],
            ),
            (st(0o600, 7, 7), &st(0o1777, 7, 7), ann, &[]),
            (st(0o600, 8, 7), &open, ann, &[OWNED_BY_OTHER]),
            (st(0o600, 0, 0), &open, ann, &[]),
            (st(0o600, 55, 7), &open, ann, &[OWNER_HAS_NO_ACCOUNT]),
            (st(0o600, 55, 0), &open, system, &[OWNER_HAS_NO_ACCOUNT]),
            // A service may own its key.
            (st(0o600, 8, 0), &open, system, &[]),
            (st(0o640, 7, 7), &open, system, &[]),
            (st(0o640, 0, 50), &open, system, &[READABLE_BY_GROUP]),
        ] {
            let dirs = Dirs::default().with("/d", dir);
            assert_eq!(
                check(&file, &dirs, owner, &ids).0,
                want,
                "{file:?} in {dir:?}"
            );
        }
        // The owner of a home whose account is not in /etc/passwd.
        let ldap = Owner {
            uid: Some(5000),
            gid: Some(5000),
        };
        assert!(check(&st(0o600, 5000, 5000), &Dirs::default(), ldap, &ids)
            .0
            .is_empty());
        // An agent that does not tell owners.
        let bare = Stat {
            mode: 0o660,
            ..Default::default()
        };
        assert!(check(&bare, &Dirs::default(), ann, &ids).0.is_empty());
    }
}

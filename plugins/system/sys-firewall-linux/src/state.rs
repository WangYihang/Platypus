//! firewall_state: what the kernel does with a packet that comes in and that
//! no rule names. Computed from the same output list_firewall_rules reads.

use crate::nft_tokens;
use serde::Serialize;
use std::collections::BTreeMap;

/// Interfaces of this host's own bridges and tunnels to containers: letting
/// everything in from them opens nothing to the outside.
const LOCAL_INTERFACES: &[&str] = &[
    "lo", "docker", "br-", "virbr", "veth", "cni", "podman", "lxc", "lxd",
];
/// Chains that lead to each other end somewhere.
const MAX_DEPTH: usize = 32;
/// Rules looked at, each time a chain is entered.
const MAX_RULES: usize = 200_000;

/// In order: of what two tools say, the later one counts. A tool that failed
/// may have hidden that everything is dropped.
#[derive(Serialize, Clone, Copy, Debug, PartialEq, PartialOrd)]
#[serde(rename_all = "snake_case")]
pub enum State {
    /// Neither nft nor iptables is installed.
    NoTool,
    /// Nothing is dropped.
    Open,
    /// Something is dropped, but not what no rule allows.
    Partial,
    Unknown,
    DefaultDeny,
}

#[derive(Serialize, Clone, Debug, PartialEq)]
pub struct Family {
    pub family: &'static str,
    pub state: State,
    pub backend: &'static str,
    /// Rules in the chains that see what comes in.
    pub rules: usize,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub reason: String,
}

impl Family {
    pub fn unknown(family: &'static str, reason: &str) -> Self {
        Family {
            family,
            state: State::Unknown,
            backend: "",
            rules: 0,
            reason: reason.chars().take(200).collect(),
        }
    }
}

/// What a tool printed, or why it did not. None: it is not installed.
pub type Output = Option<Result<String, String>>;

/// families sums up what nft and the two iptables tools printed.
pub fn families(nftables: &Output, v4: &Output, v6: &Output) -> Vec<Family> {
    let of = |family, legacy: &Output| {
        let one = |out: &Output, read: fn(&str, &'static str) -> Family| match out {
            None => None,
            Some(Ok(text)) => Some(read(text, family)),
            Some(Err(why)) => Some(Family::unknown(family, why)),
        };
        match (one(nftables, nft), one(legacy, iptables)) {
            (Some(a), Some(b)) => strongest(a, b),
            (Some(one), None) | (None, Some(one)) => one,
            // One of the iptables tools is there, for the other family.
            (None, None) if v4.is_some() || v6.is_some() => {
                Family::unknown(family, "iptables-save is not installed for this family")
            }
            (None, None) => Family {
                state: State::NoTool,
                ..Family::unknown(family, "neither nft nor iptables-save is installed")
            },
        }
    };
    vec![of("ipv4", v4), of("ipv6", v6)]
}

/// strongest joins what nftables and iptables-legacy say: a packet has to
/// pass both.
fn strongest(a: Family, b: Family) -> Family {
    if b.state > a.state {
        b
    } else {
        a
    }
}

#[derive(Clone, Debug, PartialEq)]
enum Verdict {
    Accept,
    Drop,
    /// The next rule decides.
    Continue,
    Return,
    Jump(String),
    Goto(String),
}

#[derive(Debug, PartialEq)]
enum When {
    Always,
    /// For all that comes in from an interface to the outside.
    Interface,
    Sometimes,
}

#[derive(Debug)]
struct Rule {
    when: When,
    verdict: Verdict,
}

impl Rule {
    fn new(conditions: &[&str], verdict: Verdict) -> Self {
        let when = match conditions[..] {
            [] => When::Always,
            ["iifname" | "iif" | "-i", name] => interface(name),
            _ => When::Sometimes,
        };
        // Broken packets are no service that someone reaches.
        let invalid = conditions
            .last()
            .is_some_and(|c| c.eq_ignore_ascii_case("invalid"));
        match verdict {
            Verdict::Drop if invalid => Rule {
                when,
                verdict: Verdict::Continue,
            },
            _ => Rule { when, verdict },
        }
    }
}

#[derive(Default, Debug)]
struct Chain {
    /// It is where the kernel starts with what comes in.
    input: bool,
    drops: bool,
    rules: Vec<Rule>,
}

type Chains = BTreeMap<String, Chain>;

/// Where a packet that no rule names may end.
#[derive(Default)]
struct Walk {
    dropped_some: bool,
    /// Everything from some interface is let in.
    let_in: bool,
    rules: usize,
}

impl Walk {
    /// follow returns the end of the chain for that packet.
    fn follow(&mut self, chains: &Chains, name: &str, depth: usize) -> Verdict {
        let Some(chain) = chains
            .get(name)
            .filter(|_| depth < MAX_DEPTH && self.rules < MAX_RULES)
        else {
            return Verdict::Continue;
        };
        self.rules += chain.rules.len();
        for rule in &chain.rules {
            let end = match &rule.verdict {
                Verdict::Jump(to) => match self.follow(chains, to, depth + 1) {
                    Verdict::Return => Verdict::Continue,
                    end => end,
                },
                Verdict::Goto(to) => match self.follow(chains, to, depth + 1) {
                    Verdict::Continue => Verdict::Return,
                    end => end,
                },
                other => other.clone(),
            };
            match (&rule.when, end) {
                (_, Verdict::Continue) => {}
                (When::Always, end) => return end,
                (_, Verdict::Drop) => self.dropped_some = true,
                (When::Interface, Verdict::Accept) => self.let_in = true,
                _ => {}
            }
        }
        Verdict::Continue
    }
}

fn judge(chains: &Chains) -> (State, usize) {
    let mut walk = Walk::default();
    let mut denied = false;
    for (name, chain) in chains.iter().filter(|(_, c)| c.input) {
        denied |= match walk.follow(chains, name, 0) {
            Verdict::Drop => true,
            Verdict::Accept => false,
            _ => chain.drops,
        };
    }
    let state = match denied {
        true if !walk.let_in => State::DefaultDeny,
        false if !walk.dropped_some => State::Open,
        _ => State::Partial,
    };
    (state, walk.rules)
}

// ---- nftables ----

/// nft reads `nft list ruleset` for one family, "ipv4" or "ipv6".
pub fn nft(ruleset: &str, family: &'static str) -> Family {
    let mut all = Chains::new();
    let mut blocks: Vec<&str> = Vec::new();
    for line in ruleset.lines().map(str::trim) {
        if line == "}" {
            blocks.pop();
        } else if let Some(opened) = line.strip_suffix('{') {
            blocks.push(opened.trim());
        } else if let [table, chain] = blocks[..] {
            let names = (table.strip_prefix("table "), chain.strip_prefix("chain "));
            let (Some(table), Some(chain)) = names else {
                continue;
            };
            if in_family(table, family) {
                let key = format!("{table}/{chain}");
                nft_line(all.entry(key).or_default(), line, table, family);
            }
        }
    }
    let (state, rules) = judge(&all);
    Family {
        family,
        state,
        backend: "nftables",
        rules,
        reason: String::new(),
    }
}

fn in_family(table: &str, family: &str) -> bool {
    let own = if family == "ipv4" { "ip " } else { "ip6 " };
    table.starts_with(own) || table.starts_with("inet ")
}

fn nft_line(chain: &mut Chain, line: &str, table: &str, family: &str) {
    if line.starts_with("type ") {
        chain.input = line.contains(" hook input ");
        chain.drops = line.contains("policy drop");
    } else if !line.is_empty() && !line.starts_with("comment ") && !line.starts_with('#') {
        chain.rules.extend(nft_rule(line, table, family));
    }
}

/// nft_rule is None for a rule about the other family.
fn nft_rule(line: &str, table: &str, family: &str) -> Option<Rule> {
    let tokens = nft_tokens(line);
    let mut rest: Vec<&str> = tokens.iter().map(String::as_str).collect();
    if let Some(at) = rest.windows(2).position(|w| w == ["meta", "nfproto"]) {
        let of = rest.get(at + 2).copied().unwrap_or_default();
        if of != family {
            return None;
        }
        rest.drain(at..at + 3);
    }
    let mut conditions = Vec::new();
    let mut verdict = Verdict::Continue;
    let mut i = 0;
    while i < rest.len() {
        let next = || format!("{table}/{}", rest.get(i + 1).unwrap_or(&""));
        verdict = match rest[i] {
            "accept" => Verdict::Accept,
            "drop" | "reject" => Verdict::Drop,
            "return" => Verdict::Return,
            "jump" => Verdict::Jump(next()),
            "goto" => Verdict::Goto(next()),
            // Statements that let the packet go on.
            "counter" => {
                i += if rest.get(i + 1) == Some(&"packets") {
                    5
                } else {
                    1
                };
                continue;
            }
            "log" | "comment" => {
                i += statement_len(&rest[i..]);
                continue;
            }
            word => {
                conditions.push(word);
                i += 1;
                continue;
            }
        };
        break;
    }
    Some(Rule::new(&conditions, verdict))
}

/// statement_len is how many words a log or a comment has.
fn statement_len(rest: &[&str]) -> usize {
    const OPTIONS: &[&str] = &[
        "prefix",
        "level",
        "group",
        "snaplen",
        "queue-threshold",
        "flags",
    ];
    if rest[0] == "comment" {
        return 2;
    }
    let mut n = 1;
    while rest.get(n).is_some_and(|w| OPTIONS.contains(w)) {
        n += 2;
    }
    n
}

fn interface(name: &str) -> When {
    let name = name.trim_matches('"');
    match LOCAL_INTERFACES
        .iter()
        .any(|p| name == *p || *p != "lo" && name.starts_with(p))
    {
        true => When::Sometimes,
        false => When::Interface,
    }
}

// ---- iptables ----

/// iptables reads the filter table of `iptables-save` or `ip6tables-save`.
pub fn iptables(saved: &str, family: &'static str) -> Family {
    let mut chains = Chains::new();
    let mut table = "";
    for line in saved.lines().map(str::trim) {
        if let Some(name) = line.strip_prefix('*') {
            table = name;
        } else if table != "filter" {
            continue;
        } else if let Some(rest) = line.strip_prefix(':') {
            let mut words = rest.split_whitespace();
            let name = words.next().unwrap_or_default();
            let chain = chains.entry(name.to_string()).or_default();
            chain.input = name == "INPUT";
            chain.drops = words.next() == Some("DROP");
        } else if let Some(rest) = line.strip_prefix("-A ") {
            let words = nft_tokens(rest);
            if let Some((name, args)) = words.split_first() {
                let rule = iptables_rule(args);
                chains.entry(name.clone()).or_default().rules.push(rule);
            }
        }
    }
    let (state, rules) = judge(&chains);
    Family {
        family,
        state,
        backend: "iptables",
        rules,
        reason: String::new(),
    }
}

fn iptables_rule(args: &[String]) -> Rule {
    let mut conditions: Vec<&str> = Vec::new();
    let mut verdict = Verdict::Continue;
    let mut i = 0;
    while i < args.len() {
        let next = args.get(i + 1).map(String::as_str).unwrap_or_default();
        match args[i].as_str() {
            "-j" | "--jump" => {
                verdict = match next {
                    "ACCEPT" => Verdict::Accept,
                    "DROP" | "REJECT" => Verdict::Drop,
                    "RETURN" => Verdict::Return,
                    // A target such as LOG is no chain, and goes on.
                    chain => Verdict::Jump(chain.to_string()),
                };
                break; // What follows are options of the target.
            }
            "-g" | "--goto" => {
                verdict = Verdict::Goto(next.to_string());
                break;
            }
            "-m" if next == "comment" => i += 2,
            "--comment" => i += 2,
            word => {
                conditions.push(word);
                i += 1;
            }
        }
    }
    Rule::new(&conditions, verdict)
}

#[cfg(test)]
mod tests {
    use super::*;

    fn v4(rules: &str, policy: &str) -> State {
        nft(&format!("table inet filter {{\n\tchain in {{\n\t\ttype filter hook input priority filter; policy {policy};\n{rules}\n\t}}\n\tchain more {{\n\t\tdrop\n\t}}\n\tchain some {{\n\t\ttcp dport 22 accept\n\t}}\n}}\n"), "ipv4").state
    }

    #[test]
    fn nft_ends() {
        for (rules, policy, want) in [
            ("", "accept", State::Open),
            ("", "drop", State::DefaultDeny),
            ("tcp dport 22 accept", "drop", State::DefaultDeny),
            ("accept", "drop", State::Open),
            ("ct state invalid drop", "accept", State::Open),
            ("ip saddr { 192.0.2.1 } drop", "accept", State::Partial),
            (
                "tcp dport 22 accept\ncounter packets 1 bytes 2 drop",
                "accept",
                State::DefaultDeny,
            ),
            (
                "log prefix \"drop it\" level warn reject with icmpx admin-prohibited",
                "accept",
                State::DefaultDeny,
            ),
            ("jump some\njump more", "accept", State::DefaultDeny),
            ("goto some\ndrop", "accept", State::Open),
            (
                "iifname \"lo\" accept\niifname \"docker0\" accept",
                "drop",
                State::DefaultDeny,
            ),
            ("iifname \"eth0\" accept", "drop", State::Partial),
            ("iifname \"eth1\" drop", "accept", State::Partial),
            ("meta nfproto ipv6 drop", "accept", State::Open),
            ("meta nfproto ipv4 drop", "accept", State::DefaultDeny),
            ("comment \"drop\"", "accept", State::Open),
        ] {
            assert_eq!(v4(rules, policy), want, "{rules} / {policy}");
        }
    }

    #[test]
    fn nft_families_and_other_hooks() {
        let text = "table ip filter {\n\tchain INPUT {\n\t\ttype filter hook input priority filter; policy drop;\n\t\ttcp dport 22 counter packets 0 bytes 0 accept\n\t}\n}\ntable inet t {\n\tchain fwd {\n\t\ttype filter hook forward priority filter; policy drop;\n\t}\n\tset s {\n\t\ttype ipv4_addr\n\t}\n}\n";
        let (v4, v6) = (nft(text, "ipv4"), nft(text, "ipv6"));
        assert_eq!((v4.state, v4.rules), (State::DefaultDeny, 1));
        assert_eq!((v6.state, v6.rules), (State::Open, 0));
    }

    // As firewalld 2.x writes it, shortened.
    #[test]
    fn firewalld() {
        let zone = |last: &str| {
            format!(
                "table inet firewalld {{
	chain filter_INPUT {{
		type filter hook input priority filter + 10; policy accept;
		ct state {{ established, related }} accept
		iifname \"lo\" accept
		ct state invalid drop
		jump filter_INPUT_ZONES
		reject with icmpx admin-prohibited
	}}
	chain filter_INPUT_ZONES {{
		goto filter_IN_public
	}}
	chain filter_IN_public {{
		jump filter_IN_public_allow
		{last}
	}}
	chain filter_IN_public_allow {{
		tcp dport 22 accept
	}}
}}
"
            )
        };
        assert_eq!(
            nft(&zone("reject with icmpx admin-prohibited"), "ipv6").state,
            State::DefaultDeny
        );
        assert_eq!(nft(&zone("accept"), "ipv6").state, State::Open);
        let by_interface = zone("accept").replace("goto", "iifname \"eth0\" goto");
        assert_eq!(nft(&by_interface, "ipv6").state, State::Partial);
    }

    #[test]
    fn iptables_ends() {
        for (lines, want) in [
            (":INPUT ACCEPT [0:0]", State::Open),
            (":INPUT DROP [0:0]\n-A INPUT -i lo -j ACCEPT", State::DefaultDeny),
            (":INPUT ACCEPT [0:0]\n-A INPUT -p tcp --dport 22 -j ACCEPT\n-A INPUT -m comment --comment \"no more\" -j REJECT --reject-with icmp-port-unreachable", State::DefaultDeny),
            (":INPUT ACCEPT [0:0]\n:f2b - [0:0]\n-A INPUT -p tcp -j f2b\n-A f2b -s 10.0.0.1/32 -j DROP\n-A f2b -j RETURN", State::Partial),
            (":INPUT ACCEPT [0:0]\n-A INPUT -j LOG --log-prefix \"-j DROP\"", State::Open),
            (":INPUT ACCEPT [0:0]\n:a - [0:0]\n-A INPUT -j a\n-A a -j a", State::Open),
            (":INPUT ACCEPT [0:0]\nCOMMIT\n*nat\n:INPUT DROP [0:0]", State::Open),
        ] {
            assert_eq!(iptables(&format!("*filter\n{lines}\nCOMMIT\n"), "ipv4").state, want, "{lines}");
        }
    }

    #[test]
    fn what_the_tools_say_together() {
        let states = |nft: &Output, v4: &Output, v6: &Output| {
            families(nft, v4, v6)
                .iter()
                .map(|f| f.state)
                .collect::<Vec<_>>()
        };
        let deny = Some(Ok("*filter\n:INPUT DROP [0:0]\nCOMMIT\n".to_string()));
        let open = Some(Ok(String::new()));
        let failed = Some(Err("Operation not permitted".to_string()));
        assert_eq!(states(&None, &None, &None), [State::NoTool, State::NoTool]);
        assert_eq!(states(&open, &None, &None), [State::Open, State::Open]);
        assert_eq!(
            states(&open, &deny, &None),
            [State::DefaultDeny, State::Open]
        );
        assert_eq!(
            states(&None, &deny, &None),
            [State::DefaultDeny, State::Unknown]
        );
        assert_eq!(
            states(&failed, &deny, &open),
            [State::DefaultDeny, State::Unknown]
        );
        assert_eq!(
            families(&failed, &None, &None)[0].reason,
            "Operation not permitted"
        );
    }

    #[test]
    fn the_stronger_one_counts() {
        let open = Family {
            state: State::Open,
            ..Family::unknown("ipv4", "")
        };
        let deny = Family {
            state: State::DefaultDeny,
            backend: "iptables",
            ..open.clone()
        };
        assert_eq!(strongest(open.clone(), deny.clone()), deny);
        assert_eq!(strongest(deny.clone(), open), deny);
    }
}

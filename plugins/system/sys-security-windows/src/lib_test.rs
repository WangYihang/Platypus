use super::*;

/// A host where all is well, to change one thing in.
fn good() -> serde_json::Value {
    serde_json::json!({
        "errors": {}, "now_unix": 1_800_000_000, "product": "WinNT",
        "defender": {"start": 2, "running": true, "signatures_unix": 1_799_900_000,
            "realtime_off": {"policy": null, "local": null}, "off": {"policy": null, "local": 0},
            "passive": {"policy": null, "local": 0}, "forced_passive": null,
            "registered": ["{D68DDC3A-831F-4fae-9E44-DA132C1ACF46}"]},
        "firewall": {"running": true, "profiles": [profile(1, None), profile(1, None), profile(1, None)]},
        "rdp": {"denied": {"policy": null, "local": 0}, "nla": {"policy": null, "local": 1}},
        "smb1": {"start": 2, "value": null, "driver": false},
        "uac": {"enabled": 1, "prompt": 5},
        "autologon": {"on": "0", "password": false},
        "bitlocker": {"enclosure": 10, "protection": 1},
        "administrators": ["S-1-5-21-1-2-3-500", "S-1-5-21-9-9-9-512"],
        "guest_on": false
    })
}

fn profile(on: i64, inbound: Option<i64>) -> serde_json::Value {
    serde_json::json!({"EnableFirewall": {"policy": null, "local": on}, "DefaultInboundAction": {"policy": null, "local": inbound}})
}

fn scan_of(v: serde_json::Value) -> Scan {
    scan(
        &ScanRequest::default(),
        &Ok(serde_json::from_value(v).unwrap()),
    )
}

/// What a check says after one change: its findings with severity, or its
/// status with the reason.
fn after(check: &str, change: impl Fn(&mut serde_json::Value)) -> String {
    let mut v = good();
    change(&mut v);
    let scan = scan_of(v);
    let own = |id: &str| id == check;
    // Nothing else changes with it.
    for c in scan.checks.iter().filter(|c| !own(c.id)) {
        assert_eq!(
            (c.finding_count, c.error.as_str()),
            (0, ""),
            "{} after a change of {check}",
            c.id
        );
    }
    let result = scan.checks.iter().find(|c| own(c.id)).unwrap();
    if result.status != "ok" {
        return format!("{} {}", result.status, result.error)
            .trim()
            .to_string();
    }
    let found: Vec<String> = scan
        .findings
        .iter()
        .map(|f| {
            assert!(f.id.starts_with(check) && f.check_id == check, "{}", f.id);
            format!(
                "{} {}: {}",
                f.id.strip_prefix(check).unwrap(),
                f.severity,
                f.evidence
            )
        })
        .collect();
    found.join("; ")
}

#[test]
fn all_is_well() {
    let scan = scan_of(good());
    assert!(scan.findings.is_empty());
    assert!(scan.checks.iter().all(|c| c.status == "ok"));
    assert_eq!(scan.checks.len(), CHECKS.len());
}

#[test]
fn defender() {
    let d = "windows.defender";
    assert_eq!(
        after(d, |v| v["defender"]["realtime_off"]["local"] = 1.into()),
        ".realtime_off high: DisableRealtimeMonitoring = 1"
    );
    // A policy counts before what the host sets, both ways.
    assert_eq!(
        after(d, |v| v["defender"]["realtime_off"]["policy"] = 1.into()),
        ".realtime_off high: DisableRealtimeMonitoring = 1, set by a policy"
    );
    assert_eq!(
        after(d, |v| v["defender"]["realtime_off"] =
            serde_json::json!({"policy": 0, "local": 1})),
        ""
    );
    assert_eq!(
        after(d, |v| v["defender"]["signatures_unix"] =
            1_799_000_000.into()),
        ".signatures_old medium: last updated 11 days ago"
    );
    // Another antivirus is in charge, or perhaps one is.
    assert_eq!(
        after(d, |v| v["defender"]["registered"] = serde_json::json!([
            "{D68DDC3A-831F-4fae-9E44-DA132C1ACF46}",
            "{1}"
        ])),
        "skipped"
    );
    assert!(after(d, |v| v["defender"]["forced_passive"] = 1.into())
        .starts_with("error Defender is passive"));
    // A desktop knows that there is no other.
    assert!(after(d, |v| v["defender"]["running"] = false.into())
        .starts_with(".off high: the service WinDefend is not running (Start = 2)"));
    assert!(after(d, |v| {
        v["defender"]["running"] = false.into();
        v["defender"]["registered"] = ().into();
    })
    .starts_with("error Defender is not running"));
    assert!(after(d, |v| {
        v["defender"]["running"] = false.into();
        v["product"] = "ServerNT".into();
    })
    .starts_with("error Defender is not running"));
    assert!(
        after(d, |v| v["defender"] = serde_json::json!({"start": null}))
            .starts_with("error Defender is not installed")
    );
    assert!(after(d, |v| v["defender"]["signatures_unix"] = ().into()).starts_with("error the age"));
}

#[test]
fn firewall() {
    let f = "windows.firewall";
    assert_eq!(
        after(f, |v| v["firewall"]["profiles"][2] = profile(0, None)),
        ".off medium: public: EnableFirewall = 0"
    );
    assert_eq!(
        after(f, |v| v["firewall"]["profiles"][0]["EnableFirewall"]
            ["policy"] = 0.into()),
        ".off medium: domain: EnableFirewall = 0, set by a policy"
    );
    assert_eq!(
        after(
            f,
            |v| v["firewall"]["profiles"][1] =
                serde_json::json!({"EnableFirewall": {"policy": 1, "local": 0}})
        ),
        ""
    );
    assert_eq!(
        after(f, |v| v["firewall"]["profiles"][1] = profile(1, Some(0))),
        ".inbound_allowed medium: private: DefaultInboundAction = 0"
    );
    assert!(after(f, |v| v["firewall"]["running"] = false.into()).contains("mpssvc is not running"));
    assert!(
        after(f, |v| v["firewall"]["profiles"][1] = serde_json::json!({})).starts_with("error")
    );
    // One that is not known does not hide one that is off.
    assert!(after(f, |v| {
        v["firewall"]["profiles"][0] = serde_json::json!({});
        v["firewall"]["profiles"][2] = profile(0, None);
    })
    .starts_with(".off medium: public"));
}

#[test]
fn network() {
    let nla_off = |v: &mut serde_json::Value| v["rdp"]["nla"]["local"] = 0.into();
    assert_eq!(
        after("windows.rdp", nla_off),
        ".no_nla medium: fDenyTSConnections = 0\nUserAuthentication = 0"
    );
    assert_eq!(
        after("windows.rdp", |v| {
            nla_off(v);
            v["rdp"]["denied"]["policy"] = 1.into()
        }),
        ""
    );
    assert!(after("windows.rdp", |v| v["rdp"]["nla"]["local"] = ().into()).starts_with("error"));

    let smb1 = |value: serde_json::Value| {
        after(
            "windows.smb1",
            |v| v["smb1"] = serde_json::json!({"start": 2, "driver": true, "value": value}),
        )
    };
    assert!(smb1(().into()).starts_with(".server_on medium"));
    assert!(smb1(1.into()).starts_with(".server_on medium"));
    assert_eq!(smb1(0.into()), "");
}

#[test]
fn accounts() {
    let a = "windows.administrators";
    assert_eq!(
        after(a, |v| v["administrators"] = serde_json::json!([
            "S-1-5-11",
            "S-1-5-21-9-9-9-513",
            "S-1-5-21-9-9-9-1513"
        ])),
        ".everybody high: Authenticated Users (S-1-5-11)\nDomain Users (S-1-5-21-9-9-9-513)"
    );
    assert!(after(a, |v| v["administrators"] = ().into()).starts_with("error"));
    assert!(after(a, |v| v["administrators"] = serde_json::json!([])).starts_with("error"));
    assert!(after("windows.guest", |v| v["guest_on"] = true.into()).starts_with(".enabled medium"));
    assert!(after("windows.guest", |v| v["guest_on"] = ().into()).starts_with("error"));
    assert_eq!(
        after("windows.autologon", |v| v["autologon"]["on"] = "1".into()),
        ".on low: AutoAdminLogon = 1"
    );
    assert!(after("windows.autologon", |v| v["autologon"]["password"] =
        true.into())
    .starts_with(".password high"));
}

#[test]
fn domain_controller() {
    let mut v = good();
    v["product"] = "LanmanNT".into();
    v["administrators"] = ().into();
    v["guest_on"] = ().into();
    let skipped: Vec<_> = scan_of(v)
        .checks
        .into_iter()
        .filter(|c| c.status == "skipped")
        .map(|c| c.id)
        .collect();
    assert_eq!(skipped, ["windows.administrators", "windows.guest"]);
}

#[test]
fn system() {
    assert_eq!(
        after("windows.uac", |v| v["uac"]["enabled"] = 0.into()),
        ".off medium: EnableLUA = 0"
    );
    assert_eq!(
        after("windows.uac", |v| v["uac"]["prompt"] = 0.into()),
        ".no_prompt low: ConsentPromptBehaviorAdmin = 0"
    );
    let drive = |enclosure: i64, protection: serde_json::Value| {
        after(
            "windows.bitlocker",
            |v| {
                v["bitlocker"] =
                    serde_json::json!({"enclosure": enclosure, "protection": protection})
            },
        )
    };
    assert!(drive(10, 2.into()).starts_with(".off medium"));
    assert!(drive(10, ().into()).starts_with("error"));
    assert!(drive(1, 5.into()).starts_with(".suspended low"));
    // A server or a virtual machine.
    assert_eq!(drive(1, 2.into()), "skipped");
    assert_eq!(drive(1, ().into()), "skipped");
    let unknown = after("windows.bitlocker", |v| {
        v["bitlocker"] = serde_json::json!({"enclosure": null, "protection": 0})
    });
    assert!(unknown.starts_with("error the kind of case"));
}

/// What was not read is an error of the checks, never a pass.
#[test]
fn not_read() {
    let nothing = scan_of(serde_json::json!({}));
    assert!(nothing
        .checks
        .iter()
        .all(|c| c.status == "error" && !c.error.is_empty()));
    let failed = scan(
        &ScanRequest::default(),
        &Err("PowerShell took too long".into()),
    );
    assert!(failed
        .checks
        .iter()
        .all(|c| c.status == "error" && c.error == "PowerShell took too long"));
    let mut v = good();
    v["errors"]["uac"] = "0x80070005".into();
    let uac = scan_of(v)
        .checks
        .into_iter()
        .find(|c| c.id == "windows.uac")
        .unwrap();
    assert_eq!(
        (uac.status, uac.error.as_str()),
        ("error", "access is denied")
    );
}

#[test]
fn only_what_is_asked_for() {
    let ids = |req: &str| -> Vec<_> {
        let probe = Ok(serde_json::from_value(good()).unwrap());
        scan(&serde_json::from_str(req).unwrap(), &probe)
            .checks
            .into_iter()
            .map(|c| c.id)
            .collect()
    };
    assert_eq!(ids(r#"{"checkIds":["windows.uac"]}"#), ["windows.uac"]);
    assert_eq!(
        ids(r#"{"categories":["accounts"]}"#),
        [
            "windows.administrators",
            "windows.guest",
            "windows.autologon"
        ]
    );
    assert_eq!(ids("{}").len(), list().checks.len());
}

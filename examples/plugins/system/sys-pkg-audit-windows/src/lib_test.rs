use super::*;

fn items(json: &str) -> Vec<Item> {
    page(Ok(ExecOutput {
        stdout: json.replace('\n', ""), // The script prints it on one line.
        ..Default::default()
    }))
    .items
}

fn pending(json: &str) -> Pending {
    let found = items(json).into_iter().find_map(|i| match i {
        Item::Pending(p) => Some(p),
        _ => None,
    });
    found.expect("a pending item")
}

const FOUND: &str = r#"{"errors":{},"build":"20348.587","reboot":["SOFTWARE\\X"],
  "service_start":3,"no_auto_update":null,"au_options":4,"level":4,
  "wsus":"https://me:secret@wsus.corp:8531/x","searched_unix":1700000000,"installed_unix":1690000000,"result":2,"cached":true,
  "updates":[
    {"title":"Treiber","severity":null,"kb":[],"categories":["cd5ffd1e-e932-4e3a-bf74-18bf0b1bbd83"]},
    {"title":"2023-11 累积更新 (KB5032198)","severity":"Critical","kb":["5032198"],"categories":[]},
    {"title":"Defender","severity":null,"kb":["2267602"],"categories":["e0789628-ce08-4437-be74-2495b842f43b"]},
    {"title":"Fix","severity":null,"kb":"5031001","categories":"0FA1201D-4330-4FA8-8AE9-B877473B6441"}]}"#;

#[test]
fn missing_updates() {
    let got = pending(FOUND);
    assert_eq!((got.updates_total, got.security_total), (3, 2));
    assert_eq!(got.installed_unix, Some(1690000000));
    assert_eq!(got.unknown, "");
    // Security updates first.
    assert_eq!(
        got.updates[0],
        Update {
            name: "2023-11 累积更新 (KB5032198)".into(),
            repository: "WSUS wsus.corp:8531".into(),
            security: "yes",
            severity: "Critical".into(),
            advisory: "KB5032198".into(),
        }
    );
    assert_eq!(
        (got.updates[1].security, got.updates[1].advisory.as_str()),
        ("yes", "KB5031001")
    );
    assert_eq!(
        (got.updates[2].security, got.updates[2].advisory.as_str()),
        ("no", "")
    );
}

#[test]
fn state_of_the_host() {
    let got = items(FOUND);
    assert!(got.contains(&Item::Restart {
        required: true,
        reliable: true,
        running: "Windows 20348.587".into()
    }));
    assert!(got.contains(&Item::Lists {
        manager: "windows",
        refreshed_unix: 1700000000
    }));
    let settings: Vec<_> = got
        .iter()
        .filter_map(|i| match i {
            Item::Automatic { name, value } => Some((*name, value.as_str())),
            _ => None,
        })
        .collect();
    let want = [
        ("NotificationLevel", "4"),
        ("AUOptions", "4"),
        ("wuauserv.Start", "3"),
        ("WUServer", "wsus.corp:8531"),
    ];
    assert_eq!(settings, want);
    assert!(!serde_json::to_string(&got).unwrap().contains("secret"));
}

#[test]
fn nothing_missing() {
    let got = pending(r#"{"result":2,"cached":true,"updates":[],"searched_unix":1700000000}"#);
    assert_eq!((got.unknown.as_str(), got.updates_total), ("", 0));
}

/// What nobody knows is never "nothing is missing".
#[test]
fn not_known() {
    for (json, want) in [
        (r#"{"result":2,"updates":[]}"#, "not searched"),
        (
            r#"{"result":4,"updates":[],"searched_unix":1700000000}"#,
            "result 4",
        ),
        (r#"{"searched_unix":1700000000}"#, "no result"),
        (r#"{"searched_unix":1700000000,"result":-1}"#, "too long"),
        (
            r#"{"result":2,"cached":false,"updates":[],"searched_unix":1700000000}"#,
            "no longer has",
        ),
        (
            r#"{"errors":{"automatic":"0x80070005"}}"#,
            "last search is not known",
        ),
        (r#"{"errors":{"updates":"0x80070422"}}"#, "turned off"),
        (r#"{"errors":{"updates":"0x80070005"}}"#, "denied"),
        (r#"{"errors":{"updates":"0x8024402C"}}"#, "0x8024402C"),
        ("", "no answer"),
    ] {
        let got = pending(json);
        assert!(got.unknown.contains(want), "{json}: {:?}", got.unknown);
        assert!(got.updates.is_empty());
    }
    let refused = page(Err(HostError::OutOfScope));
    assert!(matches!(&refused.items[..], [Item::Pending(p)] if !p.unknown.is_empty()));
}

#[test]
fn unreadable_reboot_state() {
    let got = items(r#"{"errors":{"reboot":"0x80070005"}}"#);
    assert!(got.iter().any(|i| matches!(
        i,
        Item::Restart {
            required: false,
            reliable: false,
            ..
        }
    )));
    assert!(got.iter().any(|i| matches!(i, Item::Warning(_))));
    let none = items(r#"{"reboot":[]}"#);
    assert!(none.iter().any(|i| matches!(
        i,
        Item::Restart {
            required: false,
            reliable: true,
            ..
        }
    )));
}

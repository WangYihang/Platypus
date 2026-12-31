use platypus::apis::configuration::{ApiKey, Configuration};
use platypus::apis::hosts_api::list_hosts;
use std::env::var;

fn main() -> Result<(), Box<dyn std::error::Error>> {
    let config = Configuration {
        base_path: var("PLATYPUS_SERVER")?,
        api_key: Some(ApiKey { prefix: Some("Bearer".into()), key: var("PLATYPUS_TOKEN")? }),
        ..Default::default()
    };
    let project = var("PLATYPUS_PROJECT")?;

    let mut cursor = None;
    loop {
        // project, tag, q, status, os, machine_type, agent, machine, place, sort, desc, limit, cursor
        let page = list_hosts(&config, &project, None, None, None, None, None, None, None, None, None, None, Some(200), cursor.as_deref())?;
        for host in page.hosts {
            println!("{} {}", host.hostname.unwrap_or_default(), if host.online { "online" } else { "offline" });
        }
        cursor = page.next_cursor;
        if cursor.is_none() {
            return Ok(());
        }
    }
}

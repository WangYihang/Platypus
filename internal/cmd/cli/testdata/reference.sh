# The commands of the API reference. Each comment names an operation; its example
# ends at the next empty line. scripts/api_spec puts them into docs/swagger.json,
# and TestServerReference runs them, with real names for web-1, TASK and ALERT.

# operation: list_projects
platypus-cli project list

# operation: list_hosts
platypus-cli host list --tag role=web --status online

# operation: get_host
platypus-cli host show web-1

# operation: exec
platypus-cli exec web-1 -- uname -r

# operation: bulk_exec
platypus-cli exec --tag role=web --yes -- systemctl is-active nginx

# operation: bulk_task_list
platypus-cli task list

# operation: bulk_task_get
platypus-cli task show TASK

# operation: bulk_task_hosts
platypus-cli task follow TASK

# operation: bulk_task_retry
platypus-cli task retry TASK

# operation: bulk_task_cancel
platypus-cli task cancel TASK

# operation: list_alerts
platypus-cli alert list --severity critical,high

# operation: get_alert
platypus-cli alert show ALERT

# operation: acknowledge_alerts
platypus-cli alert ack ALERT

# operation: take_alerts
platypus-cli alert take ALERT

# operation: release_alerts
platypus-cli alert take --release ALERT

# operation: list_problems
platypus-cli problem list --severity critical,high

# operation: fs_download
platypus-cli cp web-1:/etc/hosts hosts.txt

# operation: fs_upload_start
platypus-cli cp hosts.txt web-1:/tmp/hosts.txt --force

# operation: open_terminal
platypus-cli terminal web-1

"""The code of the API reference: reference.py web-1

Each comment names an operation; its example ends at the next empty line. The
website and the server show them (scripts/api_spec), in all languages the same."""

import sys

from platypus_client import Client

client = Client()
host = client.host(sys.argv[1])

# operation: list_projects
for name in client.projects():
    print(name)

# operation: list_hosts
for h in client.hosts(tags=["role=web"], status="online"):
    print(h.name, h.os, h.address)

# operation: exec
result = host.exec("uname", "-r")
print(result.exit_code, result.stdout)

# operation: bulk_exec
task = client.exec("systemctl", "is-active", "nginx", tags=["role=web"])
print(task.id)

id = task.id

# operation: bulk_task_hosts
for result in task.results():
    print(result.host, result.state, result.stdout)

# operation: bulk_task_get
task = client.task(id)
print(task.title, task.finished, task.counts)

# operation: bulk_task_list
for t in client.tasks():
    print(t.id, t.title, t.finished)

# operation: bulk_task_retry
again = task.retry()
print(again.id)

# operation: bulk_task_cancel
task.cancel()

# operation: list_alerts
for alert in client.alerts(state="open", severity="critical,high"):
    print(alert.host, alert.title)

# operation: acknowledge_alerts
client.acknowledge(*client.alerts(state="open", host=host.name))

# operation: list_problems
for problem in client.problems(severity="critical,high"):
    print(problem.host, problem.title, problem.remedy)

# operation: fs_list
for file in host.files("/etc"):
    print(file.name, file.size, file.modified)

# operation: fs_download
host.download("/etc/hosts", "hosts.txt")

# operation: fs_upload_start
host.upload("hosts.txt", "/tmp/hosts.txt", replace=True)

# operation: open_terminal
with host.terminal(columns=80, rows=24) as terminal:
    terminal.write("exec uname -r\r")
    print("".join(terminal), terminal.exit_code)

# operation: issue_install_artifact
print(client.install_command("linux"))

// The code of the API reference: go run . web-1
//
// Each comment names an operation; its example ends at the next empty line. The
// website and the server show them (scripts/api_spec), in all languages the same.
package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"

	platypus "github.com/WangYihang/Platypus/sdk/go/v2"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: reference HOST")
	}
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	client, err := platypus.New()
	if err != nil {
		return err
	}
	host, err := client.Host(ctx, os.Args[1])
	if err != nil {
		return err
	}

	// operation: list_projects
	names, err := client.Projects(ctx)
	if err != nil {
		return err
	}
	fmt.Println(names)

	// operation: list_hosts
	for h, err := range client.Hosts(ctx, platypus.Filter{Tags: []string{"role=web"}, Status: "online"}) {
		if err != nil {
			return err
		}
		fmt.Println(h.Name, h.OS, h.Address)
	}

	// operation: exec
	result, err := host.Exec(ctx, "uname", "-r")
	if err != nil {
		return err
	}
	fmt.Println(result.ExitCode, result.Stdout)

	// operation: bulk_exec
	task, err := client.Exec(ctx, platypus.Filter{Tags: []string{"role=web"}}, "systemctl", "is-active", "nginx")
	if err != nil {
		return err
	}
	fmt.Println(task.ID)

	id := task.ID

	// operation: bulk_task_hosts
	for result, err := range task.Results(ctx) {
		if err != nil {
			return err
		}
		fmt.Println(result.Host, result.State, result.Stdout)
	}

	// operation: bulk_task_get
	task, err = client.Task(ctx, id)
	if err != nil {
		return err
	}
	fmt.Println(task.Title, task.Finished, task.Counts)

	// operation: bulk_task_list
	for t, err := range client.Tasks(ctx) {
		if err != nil {
			return err
		}
		fmt.Println(t.ID, t.Title, t.Finished)
	}

	// operation: bulk_task_retry
	again, err := task.Retry(ctx)
	if err != nil {
		return err
	}
	fmt.Println(again.ID)

	// operation: bulk_task_cancel
	if err := task.Cancel(ctx); err != nil {
		return err
	}

	// operation: list_alerts
	for alert, err := range client.Alerts(ctx, platypus.AlertFilter{State: "open", Severity: "critical,high"}) {
		if err != nil {
			return err
		}
		fmt.Println(alert.Host, alert.Title)
	}

	// operation: acknowledge_alerts
	for alert, err := range client.Alerts(ctx, platypus.AlertFilter{State: "open", Host: host.Name}) {
		if err != nil {
			return err
		}
		if err := client.Acknowledge(ctx, alert); err != nil {
			return err
		}
	}

	// operation: list_problems
	for problem, err := range client.Problems(ctx, platypus.ProblemFilter{Severity: "critical,high"}) {
		if err != nil {
			return err
		}
		fmt.Println(problem.Host, problem.Title, problem.Remedy)
	}

	// operation: fs_list
	for file, err := range host.Files(ctx, "/etc") {
		if err != nil {
			return err
		}
		fmt.Println(file.Name, file.Size, file.ModTime)
	}

	// operation: fs_download
	if err := host.Download(ctx, "/etc/hosts", "hosts.txt"); err != nil {
		return err
	}

	// operation: fs_upload_start
	if err := host.Upload(ctx, "hosts.txt", "/tmp/hosts.txt", platypus.Replace()); err != nil {
		return err
	}

	// operation: open_terminal
	terminal, err := host.Terminal(ctx, 80, 24)
	if err != nil {
		return err
	}
	defer terminal.Close()
	if _, err := io.WriteString(terminal, "exec uname -r\r"); err != nil {
		return err
	}
	output, err := io.ReadAll(terminal)
	if err != nil {
		return err
	}
	fmt.Println(string(output), terminal.ExitCode)

	// operation: issue_install_artifact
	command, err := client.InstallCommand(ctx, "linux")
	if err != nil {
		return err
	}
	fmt.Println(command)

	return nil
}

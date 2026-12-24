package platypus_test

import (
	"context"
	"fmt"
	"log"
	"os"

	platypus "github.com/WangYihang/Platypus/sdk/go/v2"
)

// Lists the hosts of a project. The token needs projects:read and hosts:read.
func Example() {
	ctx := context.Background()
	client, err := platypus.New("https://platypus.example.com", os.Getenv("PLATYPUS_TOKEN"))
	if err != nil {
		log.Fatal(err)
	}
	pages := platypus.Pages(func(cursor string) (*platypus.HostListResponse, error) {
		return client.ListHosts(ctx, "my-project", &platypus.ListHostsQuery{Limit: 200, Cursor: cursor})
	})
	for page, err := range pages {
		if err != nil {
			log.Fatal(err)
		}
		for _, host := range page.Hosts {
			fmt.Println(host.Hostname, host.Online)
		}
	}
}

func ExampleClient_WaitForTask() {
	ctx := context.Background()
	client, err := platypus.New("https://platypus.example.com", os.Getenv("PLATYPUS_TOKEN"))
	if err != nil {
		log.Fatal(err)
	}
	started, err := client.BulkExec(ctx, "my-project", &platypus.BulkExecRequest{
		AgentIDs: []string{"agent-1", "agent-2"}, Command: "uptime", Async: new(true),
	})
	if platypus.IsCode(err, platypus.CodeForbidden) {
		log.Fatal("the token lacks hosts:exec")
	}
	if err != nil {
		log.Fatal(err)
	}
	task, err := client.WaitForTask(ctx, "my-project", started.BulkTaskView.ID)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(task.Counts)
}

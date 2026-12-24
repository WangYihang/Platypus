package platypus_test

import (
	"context"
	"fmt"
	"log"

	platypus "github.com/WangYihang/Platypus/sdk/go/v2"
)

// The hosts that are offline. The token needs projects:read and hosts:read.
func Example() {
	ctx := context.Background()
	client, err := platypus.New() // PLATYPUS_SERVER and PLATYPUS_TOKEN
	if err != nil {
		log.Fatal(err)
	}
	for host, err := range client.Hosts(ctx, platypus.Filter{Status: "offline"}) {
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(host.Name, host.LastSeen)
	}
}

// A command on every host with a tag.
func ExampleClient_Exec() {
	ctx := context.Background()
	client, err := platypus.New()
	if err != nil {
		log.Fatal(err)
	}
	task, err := client.Exec(ctx, platypus.Filter{Tags: []string{"role=web"}}, "uptime")
	if err != nil {
		log.Fatal(err)
	}
	for r, err := range task.Results(ctx) {
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(r.Host, r.State, r.ExitCode, r.Error, r.Stdout)
	}
}

// An operation of the API that has no call of its own.
func ExampleClient_API() {
	ctx := context.Background()
	client, err := platypus.New()
	if err != nil {
		log.Fatal(err)
	}
	project, err := client.ProjectID(ctx)
	if err != nil {
		log.Fatal(err)
	}
	host, err := client.Host(ctx, "web-1")
	if err != nil {
		log.Fatal(err)
	}
	list, err := client.API().ListHostContainers(ctx, project, host.ID, nil)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(len(list.Containers))
}

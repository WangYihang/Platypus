// Lists the hosts of a project. The token needs projects:read and hosts:read.
package main

import (
	"context"
	"fmt"
	"log"

	platypus "github.com/WangYihang/Platypus/sdk/go/v2"
)

func main() {
	client, err := platypus.New() // PLATYPUS_SERVER and PLATYPUS_TOKEN
	if err != nil {
		log.Fatal(err)
	}
	for host, err := range client.Hosts(context.Background(), platypus.Filter{}) {
		if err != nil {
			log.Fatal(err)
		}
		status := "offline"
		if host.Online {
			status = "online"
		}
		fmt.Println(host.Name, status)
	}
}

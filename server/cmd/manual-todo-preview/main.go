package main

import (
	"flag"
	"fmt"
	"os"
	"testcenter-server/services"
)

func main() {
	id := flag.String("id", "", "manual todo ID")
	owner := flag.String("owner", "", "bound platform username")
	flag.Parse()
	if *id == "" || *owner == "" {
		fmt.Fprintln(os.Stderr, "--id and --owner are required")
		os.Exit(2)
	}
	if err := services.SendManualTodoPreviewForOwner(*id, *owner); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("Preview sent once; scheduled task and notification counters unchanged.")
}

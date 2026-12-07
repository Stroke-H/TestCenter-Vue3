package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"testcenter-server/services"
	"time"
)

func main() {
	environment := flag.String("environment", "prod", "prod/test/gray")
	notify := flag.Bool("notify", false, "send normal Feishu group daily/weekly reports")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	result, err := services.RunBannerSnapshot(ctx, *environment, *notify)
	fmt.Printf("date=%s environment=%s run=%s\n", result.Day, result.Environment, result.RunID)
	for _, item := range result.Languages {
		fmt.Printf("%s: placements=%d rank=%d associations=%d unique=%d comparison=%s saved=%t error=%s\n", item.Language, item.Counts.Total, item.Counts.Rank, item.Counts.Associations, item.Counts.UniqueDramas, item.Comparison.Status, item.SnapshotID != "", item.Error)
	}
	for _, line := range result.Weekly {
		fmt.Println(line)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

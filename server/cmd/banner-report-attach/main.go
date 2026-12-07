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
	report := flag.String("report", "", "target drama report run ID")
	snapshot := flag.String("snapshot", "", "existing banner snapshot run ID")
	day := flag.String("day", "", "exact report/snapshot date YYYY-MM-DD")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := services.AttachBannerSnapshotToReport(ctx, *report, *snapshot, *day); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("Attached existing snapshots; original test results and database rows unchanged.")
}

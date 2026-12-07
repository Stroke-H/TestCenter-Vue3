package main

import (
	"context"
	"flag"
	"log"
	"testcenter-server/database"
	"testcenter-server/internal/capture"
	"time"
)

func main() {
	rulesOnly := flag.Bool("rules-only", false, "only create capture_rule_versions")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	manager := database.NewManager()
	defer manager.Close()
	db, _, err := manager.DB(ctx)
	if err != nil {
		log.Fatal("capture database unavailable")
	}
	if !*rulesOnly {
		if err = (capture.Store{DB: db}).Migrate(ctx); err != nil {
			log.Fatal("capture schema migration failed: ", err)
		}
	}
	if err = (capture.Store{DB: db}).MigrateRules(ctx); err != nil {
		log.Fatal("capture rule schema migration failed: ", err)
	}
	log.Print("capture schema ready (including capture_rule_versions)")
}

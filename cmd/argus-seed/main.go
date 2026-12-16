package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"

	"argus/src/server/source"
	"argus/src/server/store"
)

func main() {
	summary := flag.Bool("summary", false, "print the built-in source counts and checksum without writing")
	flag.Parse()
	data, err := source.Load()
	if err != nil {
		log.Fatal(err)
	}
	if *summary {
		err = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"components": len(data.Components),
			"cves":       len(data.CVEs),
			"checksum":   data.Checksum,
		})
		if err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := store.Seed(context.Background(), data); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Seeded %d components and %d CVEs (%s).\n", len(data.Components), len(data.CVEs), data.Checksum)
}

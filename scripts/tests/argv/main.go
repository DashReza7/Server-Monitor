// Test-only argument recorder: exercises the real Windows process boundary.
package main

import (
	"encoding/json"
	"os"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--fail" {
		os.Exit(7)
	}
	if len(os.Args) < 2 {
		os.Exit(2)
	}
	data, err := json.Marshal(os.Args[2:])
	if err != nil {
		panic(err)
	}
	if err := os.WriteFile(os.Args[1], data, 0600); err != nil {
		panic(err)
	}
}

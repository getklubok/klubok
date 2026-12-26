package main

import (
	"fmt"
	"os"

	"klubok/tools/analysis/skein"
)

func main() {
	dirs := os.Args[1:]
	if len(dirs) == 0 {
		dirs = []string{"./migrations"}
	}

	failed := false
	for _, dir := range dirs {
		issues, err := skein.CheckDir(dir)
		if err != nil {
			fmt.Fprintln(os.Stderr, "skein:", err)
			failed = true

			continue
		}
		for _, issue := range issues {
			fmt.Println(issue)
			failed = true
		}
	}

	if failed {
		os.Exit(1)
	}
}

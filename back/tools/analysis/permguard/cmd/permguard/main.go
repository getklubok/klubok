package main

import (
	"golang.org/x/tools/go/analysis/singlechecker"

	"klubok/tools/analysis/permguard"
)

func main() {
	singlechecker.Main(permguard.New())
}

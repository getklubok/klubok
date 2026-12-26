package main

import (
	"golang.org/x/tools/go/analysis/singlechecker"

	"klubok/tools/analysis/txrollback"
)

func main() {
	singlechecker.Main(txrollback.New())
}

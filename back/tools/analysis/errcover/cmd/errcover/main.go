package main

import (
	"golang.org/x/tools/go/analysis/singlechecker"

	"klubok/tools/analysis/errcover"
)

func main() {
	singlechecker.Main(errcover.New())
}

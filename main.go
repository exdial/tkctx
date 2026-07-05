package main

import (
	"fmt"
	"os"
)

const programName = "tkctx"

func main() {
	if len(os.Args) > 1 {
		fmt.Fprintf(os.Stderr, "%s: usage: tkctx\n", programName)
		os.Exit(1)
	}
	fmt.Println(programName)
}

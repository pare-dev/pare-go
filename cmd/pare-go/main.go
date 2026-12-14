package main

import (
	"fmt"
	"os"
)

const version = "0.0.1"

func main() {
	for _, arg := range os.Args[1:] {
		if arg == "--version" || arg == "-V" {
			fmt.Printf("pare-go %s\n", version)
			return
		}
	}
	fmt.Printf("pare-go %s (spec stub — see https://github.com/pare-dev/pare-spec)\n", version)
}

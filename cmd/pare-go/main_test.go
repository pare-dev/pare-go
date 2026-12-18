package main

import (
	"os"
	"testing"
)

func TestMainCLI(t *testing.T) {
	origArgs := os.Args
	defer func() { os.Args = origArgs }()

	for _, args := range [][]string{
		{"pare-go"},
		{"pare-go", "--version"},
		{"pare-go", "-V"},
		{"pare-go", "check"},
	} {
		os.Args = args
		main()
	}
}

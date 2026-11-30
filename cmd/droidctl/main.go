package main

import (
	"fmt"
	"io"
	"os"
)

func printUsage(w io.Writer) error {
	_, err := fmt.Fprintln(w, "Usage: droidctl")
	return err
}

func main() {
	if err := printUsage(os.Stdout); err != nil {
		os.Exit(1)
	}
}

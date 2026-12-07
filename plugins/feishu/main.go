package main

import (
	"fmt"
	"io"
	"log"
	"os"

	cat "github.com/dounx/cat/sdk/go"
)

func main() {
	out := os.Stdout
	os.Stdout = os.Stderr
	log.SetOutput(io.Discard)
	if err := cat.Serve(New(), os.Stdin, out); err != nil && err != io.EOF {
		fmt.Fprintln(os.Stderr, "plugin:", err)
		os.Exit(1)
	}
}

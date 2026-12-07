package main

import (
	_ "time/tzdata"

	cat "github.com/dounx/cat/sdk/go"
)

func main() { cat.Run(New()) }

package main

import (
	"github.com/dounx/cat/plugins/internal/feedwatch"
	cat "github.com/dounx/cat/sdk/go"
)

func main() { cat.Run(feedwatch.New(feedwatch.RSS)) }

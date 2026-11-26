package main

import (
	"embed"

	"github.com/stewlab/spod/pkg/engine"

	"ws/internal/cli"
	"ws/internal/logging"
	"ws/internal/template"
)

//go:embed templates/* README.md docs/*
var templateFS embed.FS

func main() {
	engine.Init()

	defer func() {
		if r := recover(); r != nil {
			logging.HandleCrash(r)
		}
	}()

	// Initialize embedded templates filesystem
	template.SetFS(templateFS)

	cli.Execute()
}

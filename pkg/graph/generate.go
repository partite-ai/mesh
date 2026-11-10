//go:build ignore

// generate runs gqlgen with the plugins this schema needs, in place of the
// gqlgen command, which can't load them.
package main

import (
	"fmt"
	"io"
	"log"
	"os"

	"github.com/99designs/gqlgen/api"
	"github.com/99designs/gqlgen/codegen/config"

	"github.com/partite-ai/mesh/pkg/graph/preparedoperation"
)

func main() {
	// Finds gqlgen.yml in a directory above this one, and works from there.
	cfg, err := config.LoadConfigFromDefaultLocations()
	if err != nil {
		fmt.Fprintln(os.Stderr, "failed to load config", err.Error())
		os.Exit(2)
	}
	log.SetOutput(io.Discard)
	if err := api.Generate(cfg, api.AddPlugin(preparedoperation.Plugin{})); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(3)
	}
}

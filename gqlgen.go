package mesh

import _ "embed"

//go:embed gqlgen.yml
var gqlgen string

//go:embed pkg/graph/schema.graphqls
var schema string

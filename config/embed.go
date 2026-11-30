package configassets

import _ "embed"

// DefaultMappingsJSON holds the embedded default jdk-mappings.json catalog.
//
//go:embed jdk-mappings.json
var DefaultMappingsJSON []byte

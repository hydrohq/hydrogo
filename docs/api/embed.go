// Package apidocs embeds the hand-written API specifications so the binary can
// serve and extend them without the repository checkout.
package apidocs

import _ "embed"

// PublicContent is the OpenAPI 3.1 spec for the public Pages and News API.
//
//go:embed public-content-v1.openapi.json
var PublicContent []byte

// Package superpowers embeds the reviewed native source integration payload.
package superpowers

import "embed"

// Bundle contains only the pinned metadata and source patches, never credentials.
//
//go:embed patches/*.patch baseline.json
var Bundle embed.FS

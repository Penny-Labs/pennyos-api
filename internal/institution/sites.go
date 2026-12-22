// Package institution fetches public website icons without retaining artwork.
package institution

import (
	_ "embed"
	"strings"
)

// Only directory IDs select a destination. In particular an account's free
// text institution field, the caller's headers and query are never URLs.
//
//go:embed brands.tsv
var brands string

//go:embed registry.tsv
var registry string

var sites = directory(brands, registry)

func directory(tables ...string) map[string]string {
	sites := make(map[string]string)
	for _, table := range tables {
		for line := range strings.Lines(table) {
			id, host, _ := strings.Cut(strings.TrimSpace(line), "\t")
			sites[id] = host
		}
	}
	return sites
}

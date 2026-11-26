// Package report holds the frozen check registry and the rubric scorer.
//
// check_order.json is a byte copy of oracle/expected/check_order.json (the
// frozen 346-key registry exported from patentlint 1.0.0). It is embedded so
// the WASM build can map message keys to rubric sections without a filesystem;
// TestRegistryMatchesOracle fails if the copy drifts from the oracle.
package report

import (
	"embed"
	"encoding/json"
)

//go:embed check_order.json
var registryFS embed.FS

// Bucket mirrors patentlint.check_order.CheckBucket.
type Bucket int

const (
	BucketSpec     Bucket = 1
	BucketClaims   Bucket = 2
	BucketAbstract Bucket = 3
	BucketDrawings Bucket = 4
)

// Entry is one registered check key.
type Entry struct {
	Bucket     Bucket `json:"bucket"`
	BucketName string `json:"bucket_name"`
	Group      int    `json:"group"`
	GroupName  string `json:"group_name"`
	Idx        int    `json:"idx"`
}

type registryFile struct {
	Count   int              `json:"count"`
	Entries map[string]Entry `json:"entries"`
}

// Registry is the canonical check-emission registry (ADR-149).
type Registry struct {
	Count   int
	Entries map[string]Entry
}

// LoadRegistry parses the embedded registry.
func LoadRegistry() (*Registry, error) {
	raw, err := registryFS.ReadFile("check_order.json")
	if err != nil {
		return nil, err
	}
	var rf registryFile
	if err := json.Unmarshal(raw, &rf); err != nil {
		return nil, err
	}
	return &Registry{Count: rf.Count, Entries: rf.Entries}, nil
}

// Lookup returns the registry entry for a message key.
func (r *Registry) Lookup(key string) (Entry, bool) {
	e, ok := r.Entries[key]
	return e, ok
}

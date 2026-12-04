package pagination

import (
	"context"
	"encoding/json"
	"testing"
)

// A query that doesn't return any results must still produce a list,
// so the output can be processed the same way (e.g. with `jq '.items[]'`)
// regardless of the number of results.
func TestFetchReturnsEmptyItemsAsList(t *testing.T) {
	env, err := Fetch(context.Background(), func(_ context.Context, _, _ int) (*Page[string], error) {
		return &Page[string]{}, nil
	}, Options{})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}

	got, err := json.Marshal(env.Items)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	if string(got) != `[]` {
		t.Errorf("items = %s, want []", got)
	}
}

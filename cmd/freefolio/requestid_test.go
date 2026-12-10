package main

import (
	"slices"
	"testing"
)

// -request-id is taken out of the subcommand's flags in either form.
func TestTakeRequestID(t *testing.T) {
	for _, args := range [][]string{
		{"create", "-request-id", "r1", "-path", "A.md"},
		{"create", "--request-id=r1", "-path", "A.md"},
	} {
		rest, id, err := takeRequestID(args)
		if err != nil || id != "r1" || !slices.Equal(rest, []string{"create", "-path", "A.md"}) {
			t.Fatalf("%v: rest %v id %q err %v", args, rest, id, err)
		}
	}
	if _, _, err := takeRequestID([]string{"create", "-request-id"}); err == nil {
		t.Fatal("missing value accepted")
	}
}

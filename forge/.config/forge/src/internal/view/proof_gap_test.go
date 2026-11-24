package view

import (
	"testing"

	"forge/internal/store"
)

// TestProofGapNoteInView checks that a proof gap node shows the note "proof gap".
func TestProofGapNoteInView(t *testing.T) {
	n := store.Node{
		ID: "proof-draft-keeps-row", Step: store.StepProve, Kind: store.KindProof, Title: "Proof: draft keeps its row",
		Status: store.NodeDone, Tries: 2, Gap: true, Summary: "proof gap: The search is too big.",
	}
	if info := foldOne(n, nil); info.Note != "proof gap" {
		t.Fatalf("note = %q, want proof gap", info.Note)
	}
}

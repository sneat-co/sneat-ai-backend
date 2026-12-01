package facade4sneatai

import (
	"crypto/sha256"
	"encoding/hex"
	jsonv1 "encoding/json"
	"testing"

	"github.com/sneat-co/sneat-ai-backend/actionspec"
)

func TestSemanticHashRetainsLegacyJSONBytes(t *testing.T) {
	s := actionspec.Semantic{Kind: "schedule", Schedule: &actionspec.Schedule{Repeats: "<reminder>&"}}
	data, err := jsonv1.Marshal(actionspec.Identity(s))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	want := hex.EncodeToString(sum[:8])
	if got := semanticHash(s); got != want {
		t.Fatalf("semantic hash changed: got %q, want %q", got, want)
	}
}

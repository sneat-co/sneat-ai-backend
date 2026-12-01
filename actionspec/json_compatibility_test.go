package actionspec

import "testing"

func TestParseSemanticPreservesLegacyStreamAndFieldMatching(t *testing.T) {
	got, err := ParseSemantic([]byte(`{"kind":"schedule","KIND":"birthday"} {"ignored":true}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != "birthday" {
		t.Fatalf("kind = %q, want birthday", got.Kind)
	}
	if _, err := ParseSemantic([]byte(`{"kind":"schedule","unknown":true}`)); err == nil {
		t.Fatal("accepted an unknown field")
	}
}

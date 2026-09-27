package resolve

import (
	"testing"

	"github.com/sneat-co/sneat-ai-backend/ports"
)

func family() Space {
	contacts := []ports.Contact{
		{ID: "me", Type: "person", First: "Alexander", Gender: "male", UserID: "u1"},
		{ID: "vasilisa", Type: "person", First: "Vasilisa", Gender: "female", RelatedAs: "child"},
		{ID: "alice", Type: "person", First: "Alice", Gender: "female", RelatedAs: "child"},
		{ID: "vanya", Type: "person", First: "Ivan", Nick: "Vanya", Gender: "male"},
		{ID: "mum", Type: "person", First: "Galina", Gender: "female", RelatedAs: "parent"},
		{ID: "dad", Type: "person", First: "Sergey", Gender: "male", RelatedAs: "parent"},
		{ID: "dentist", Type: "company", Title: "Dental clinic"},
	}
	return Space{Contacts: contacts, MeContactID: "me", RelationsOf: func(id string) []ports.Relation {
		if id == "me" {
			return []ports.Relation{{ContactID: "mum", Roles: []string{"parent"}}, {ContactID: "dad", Roles: []string{"parent"}}}
		}
		return nil
	}}
}

func TestResolve(t *testing.T) {
	sp := family()
	cases := []struct {
		mention string
		want    string
		outcome Outcome
	}{
		{"Vasilisa", "vasilisa", OutcomeResolved},
		{"vasilisa", "vasilisa", OutcomeResolved},
		{"Василиса", "vasilisa", OutcomeResolved},
		{"Василисе", "vasilisa", OutcomeResolved},
		{"Василисы", "vasilisa", OutcomeResolved},
		{"Alice", "alice", OutcomeResolved},
		{"Алисы", "alice", OutcomeResolved},
		{"Алисе", "alice", OutcomeResolved},
		{"Vanya", "vanya", OutcomeResolved},
		{"Вани", "vanya", OutcomeResolved},
		{"Ваня", "vanya", OutcomeResolved},
		{"Ivan", "vanya", OutcomeResolved},
		{"Mum", "mum", OutcomeResolved},
		{"мама", "mum", OutcomeResolved},
		{"папе", "dad", OutcomeResolved},
		{"Dad", "dad", OutcomeResolved},
		{"me", "me", OutcomeResolved},
		{"мне", "me", OutcomeResolved},
		{"Bob", "", OutcomeUnknown},
	}
	for _, c := range cases {
		got := Resolve(sp, c.mention, "")
		if got.Outcome != c.outcome {
			t.Errorf("%q: outcome %s, want %s (cands=%v)", c.mention, got.Outcome, c.outcome, got.Candidates)
			continue
		}
		if c.outcome == OutcomeResolved && got.Contact.ID != c.want {
			t.Errorf("%q: got %s, want %s", c.mention, got.Contact.ID, c.want)
		}
	}
}

func TestResolveAmbiguous(t *testing.T) {
	sp := family()
	sp.Contacts = append(sp.Contacts, ports.Contact{ID: "alice2", Type: "person", First: "Alice", Last: "Cooper", Gender: "female"})
	got := Resolve(sp, "Alice", "")
	if got.Outcome != OutcomeAmbiguous || len(got.Candidates) != 2 {
		t.Fatalf("expected ambiguous with 2 candidates, got %s %v", got.Outcome, got.Candidates)
	}
}

func TestResolveExplicitRelation(t *testing.T) {
	sp := family()
	got := Resolve(sp, "Galina", "mother")
	if got.Outcome != OutcomeResolved || got.Contact.ID != "mum" {
		t.Fatalf("got %+v", got)
	}
}

func TestNormalize(t *testing.T) {
	if Normalize("Василиса") != "vasilisa" {
		t.Fatalf("got %q", Normalize("Василиса"))
	}
	if normalize("Алёша") != "alesha" {
		t.Fatalf("got %q", normalize("Алёша"))
	}
}

func TestExplicitRelations(t *testing.T) {
	relations := []string{
		"father", "dad", "parent", "spouse", "partner", "wife", "husband",
		"child", "son", "daughter", "self", "me",
	}
	for _, rel := range relations {
		if _, ok := relationFromExplicit(rel); !ok {
			t.Errorf("expected %s to be recognized", rel)
		}
	}
	if _, ok := relationFromExplicit("unknown"); ok {
		t.Fatal("expected unknown to be rejected")
	}
}

func TestResolveEdgeCases(t *testing.T) {
	sp := family()

	// Empty / punctuation mention
	res := Resolve(sp, "!?. ", "")
	if res.Outcome != OutcomeUnknown {
		t.Fatalf("expected unknown for punctuation, got %s", res.Outcome)
	}

	// Normalized relation word (punctuation trimmed by normalize)
	res = Resolve(sp, "dad!", "")
	if res.Outcome != OutcomeResolved || res.Contact.ID != "dad" {
		t.Fatalf("expected dad, got %+v", res)
	}

	// Normalized relation word (capitalized Cyrillic)
	res = Resolve(sp, "ПАПА", "")
	if res.Outcome != OutcomeResolved || res.Contact.ID != "dad" {
		t.Fatalf("expected dad, got %+v", res)
	}

	// Stem match score (2) on name not in diminutives
	spBoris := Space{
		Contacts: []ports.Contact{{ID: "boris", First: "Boris"}},
	}
	resBoris := Resolve(spBoris, "Борису", "")
	if resBoris.Outcome != OutcomeResolved || resBoris.Contact.ID != "boris" {
		t.Fatalf("expected boris, got %+v", resBoris)
	}

	// Self without matching contact in space
	resSelfMissing := Resolve(Space{MeContactID: "missing"}, "me", "")
	if resSelfMissing.Outcome != OutcomeUnknown {
		t.Fatalf("expected unknown when self contact missing, got %s", resSelfMissing.Outcome)
	}

	// RelationsOf returning relation with different role
	spOtherRole := Space{
		Contacts:    []ports.Contact{{ID: "me"}, {ID: "friend1", Gender: "male"}},
		MeContactID: "me",
		RelationsOf: func(id string) []ports.Relation {
			return []ports.Relation{{ContactID: "friend1", Roles: []string{"friend"}}}
		},
	}
	resOtherRole := Resolve(spOtherRole, "father", "")
	if resOtherRole.Outcome != OutcomeUnknown {
		t.Fatalf("expected unknown for father when only friend exists, got %s", resOtherRole.Outcome)
	}

	// Fallback to legacy RelatedAs when RelationsOf is nil
	spLegacy := Space{
		Contacts: []ports.Contact{
			{ID: "me"},
			{ID: "son1", RelatedAs: "child", Gender: "male"},
			{ID: "daughter1", RelatedAs: "child", Gender: "female"},
		},
		MeContactID: "me",
	}
	resSon := Resolve(spLegacy, "son", "")
	if resSon.Outcome != OutcomeResolved || resSon.Contact.ID != "son1" {
		t.Fatalf("expected son1, got %+v", resSon)
	}

	// Prefix match on Full name
	spPrefix := Space{
		Contacts: []ports.Contact{
			{ID: "p1", Full: "Alexander Petrov"},
		},
	}
	resPrefix := Resolve(spPrefix, "Alexand", "")
	if resPrefix.Outcome != OutcomeResolved || resPrefix.Contact.ID != "p1" {
		t.Fatalf("expected p1, got %+v", resPrefix)
	}
}

func TestStemMatchAndHelpers(t *testing.T) {
	// Short strings (< 3 runes)
	if stemMatch("al", "al") {
		t.Fatal("expected false for short name")
	}
	if stemMatch("alice", "al") {
		t.Fatal("expected false for short mention")
	}
	// Identical stems
	if !stemMatch("alice", "alicy") {
		t.Fatal("expected true for alice/alicy")
	}

	// genderMatches
	if !genderMatches("", "female") || !genderMatches("male", "") {
		t.Fatal("expected true when wanted or actual is empty")
	}
	if genderMatches("male", "female") {
		t.Fatal("expected false for male vs female")
	}

	// hasRole
	if hasRole([]string{"parent"}, "child") {
		t.Fatal("expected false for missing role")
	}

	// contactByID
	if contactByID(nil, "") != nil {
		t.Fatal("expected nil for empty ID")
	}
	if contactByID([]ports.Contact{{ID: "c1"}}, "c2") != nil {
		t.Fatal("expected nil for missing ID")
	}
}


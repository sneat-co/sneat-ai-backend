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
	if normalize("Василиса") != "vasilisa" {
		t.Fatalf("got %q", normalize("Василиса"))
	}
	if normalize("Алёша") != "alesha" {
		t.Fatalf("got %q", normalize("Алёша"))
	}
}

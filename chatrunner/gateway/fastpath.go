package gateway

import (
	"regexp"

	"github.com/sneat-co/sneat-ai-backend/actionspec"
)

// Route names how a turn was answered, reported back in ChatUsage so the
// caller can see when a turn cost no model call at all.
const (
	RouteModel    = "model"
	RouteFastPath = "fastpath"
)

// The fast path exists because the measurements were embarrassing: on
// "buy milk" a small model spends most of a second -- and on a reasoning
// model ten to thirty seconds -- writing out its deliberation before
// emitting the same three fields a regexp produces instantly. Every pattern
// here must be unambiguous enough that no context could change its reading;
// anything with a contact, a quantity, a date, a conjunction or a second
// clause is left to the model, which is what the model is for.
var (
	// One bare word only: "buy milk". "buy milk and bread", "buy milk for
	// Alice" and "buy milk 3l" all carry structure this cannot represent, so
	// they deliberately fail to match and go to the model.
	buyPattern = regexp.MustCompile(`(?i)^\s*buy\s+([\p{L}\p{N}-]+)\s*$`)
	// Only the shopping list, and only an explicit instruction to empty it.
	clearPattern = regexp.MustCompile(`(?i)^\s*clear\s+groceries\s*$`)
)

// fastPath maps an unambiguous utterance straight to a semantic candidate,
// skipping the model. It returns nil for everything else, including any
// message it is not certain about: a wrong guess here is a wrong commit, so
// the patterns are anchored, whole-message, and deliberately narrow.
//
// The caller must not use it while a draft is open -- "buy milk" answering
// "which list?" means something different -- and the result still goes
// through create, validate and commit exactly like a model's candidate, so
// nothing about the protocol, the validator or the audit trail changes.
func fastPath(text string) *actionspec.Semantic {
	// Matched case-insensitively against the original text, so the object
	// keeps the user's own capitalisation on its way to the list.
	if m := buyPattern.FindStringSubmatch(text); m != nil {
		object := m[1]
		return &actionspec.Semantic{
			Kind: actionspec.KindBuy,
			Operations: []actionspec.Operation{{
				Objects: []actionspec.Text{{Text: object, Language: detectLanguage(object)}},
			}},
		}
	}
	if clearPattern.MatchString(text) {
		return &actionspec.Semantic{
			Kind:       actionspec.KindClear,
			Operations: []actionspec.Operation{{}},
		}
	}
	return nil
}

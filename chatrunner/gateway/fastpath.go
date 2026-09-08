package gateway

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/sneat-co/sneat-ai-backend/actionspec"
	"github.com/sneat-co/sneat-ai-backend/ports"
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
// anything with a contact, a date, a conjunction or a second clause is left
// to the model, which is what the model is for.
var (
	// One object, optionally followed by a quantity: "buy milk",
	// "купи молоко", "buy milk 3l", "buy milk 2 kg". A leading quantity
	// ("buy 3 apples") is not matched: telling a count from a product name
	// before the noun is exactly the judgement the model is for.
	buyPattern = regexp.MustCompile(`(?i)^\s*(?:buy|купи|купить)\s+([\p{L}][\p{L}\p{N}-]*)(?:\s+(\d+(?:[.,]\d+)?)\s*(\p{L}{1,4})?)?\s*$`)
	// "clear groceries", "очисти продукты", "clear toys". The list name is
	// resolved against the Space's own lists unless it is the default
	// shopping list, which needs no lookup.
	clearPattern = regexp.MustCompile(`(?i)^\s*(?:clear|очисти|очистить)\s+([\p{L}][\p{L}\p{N}\s-]*?)\s*$`)
)

// defaultListNames are the words that mean "the shopping list" without
// having to read the Space's lists first, in the languages the MVP speaks.
var defaultListNames = map[string]bool{
	"groceries": true, "продукты": true,
}

// conjunctions rule out a "clear" that is really about more than one thing.
var conjunctions = map[string]bool{"and": true, "or": true, "и": true, "или": true}

// fastMatch is what a pattern understood. ListName is set only when the
// candidate still needs the Space's lists to be certain which list is meant;
// everything else is ready to commit as it stands.
type fastMatch struct {
	Semantic actionspec.Semantic
	ListName string
}

// fastPath maps an unambiguous utterance straight to a semantic candidate,
// skipping the model. It returns nil for everything else, including any
// message it is not certain about: a wrong guess here is a wrong commit, so
// the patterns are anchored, whole-message, and deliberately narrow.
//
// The caller must not use it while a draft is open -- "buy milk" answering
// "which list?" means something different -- and the result still goes
// through create, validate and commit exactly like a model's candidate, so
// nothing about the protocol, the validator or the audit trail changes.
func fastPath(text string) *fastMatch {
	if m := buyPattern.FindStringSubmatch(text); m != nil {
		object := actionspec.Text{Text: m[1], Language: detectLanguage(m[1])}
		if m[2] != "" {
			quantity, err := strconv.ParseFloat(strings.Replace(m[2], ",", ".", 1), 64)
			if err != nil || quantity <= 0 {
				// An unreadable quantity is not something to silently drop:
				// committing "milk" when the user asked for "milk 3l" is a
				// quiet wrong answer. Let the model read it.
				return nil
			}
			object.Quantity, object.Unit = quantity, m[3]
		}
		return &fastMatch{Semantic: actionspec.Semantic{
			Kind:       actionspec.KindBuy,
			Operations: []actionspec.Operation{{Objects: []actionspec.Text{object}}},
		}}
	}
	if m := clearPattern.FindStringSubmatch(text); m != nil {
		words := strings.Fields(m[1])
		// A list is named in a word or three. More than that, or a
		// conjunction in the middle, means the sentence is doing something a
		// single clear cannot express -- two lists, or one item within one.
		if len(words) > 3 {
			return nil
		}
		for _, w := range words {
			if conjunctions[strings.ToLower(w)] {
				return nil
			}
		}
		name := strings.Join(words, " ")
		match := &fastMatch{Semantic: actionspec.Semantic{
			Kind:       actionspec.KindClear,
			Operations: []actionspec.Operation{{}},
		}}
		if !defaultListNames[strings.ToLower(name)] {
			// Any other name has to be checked against the Space's real
			// lists: emptying the wrong list is not recoverable from chat.
			match.ListName = name
		}
		return match
	}
	return nil
}

// matchList finds the one list a name refers to. It is deliberately
// all-or-nothing: no match and no near-match guessing, because the caller
// falls back to the model, which is a far better outcome than clearing a
// list the user did not mean.
func matchList(lists []ports.ListBrief, name string) (string, bool) {
	want := strings.ToLower(strings.TrimSpace(name))
	found := ""
	for _, l := range lists {
		if strings.ToLower(strings.TrimSpace(l.Title)) != want && !strings.EqualFold(listNameOf(l.ID), want) {
			continue
		}
		if found != "" && found != l.ID {
			return "", false // ambiguous: two lists answer to the same name
		}
		found = l.ID
	}
	return found, found != ""
}

// listNameOf is the human half of a Listus key ("buy!groceries" -> "groceries").
func listNameOf(listID string) string {
	if i := strings.IndexByte(listID, '!'); i >= 0 {
		return listID[i+1:]
	}
	return listID
}

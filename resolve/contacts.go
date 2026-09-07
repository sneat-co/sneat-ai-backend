// Package resolve turns contact mentions ("Vasilisa", "Василисе", "Vanya",
// "Mum", "папа", "me") into contact IDs using the Space's contacts and
// relationship graph. It never picks an arbitrary contact: one clear match is
// used, several candidates are reported for clarification, none is reported
// as unknown.
package resolve

import (
	"sort"
	"strings"
	"unicode"

	"github.com/sneat-co/sneat-ai-backend/ports"
)

// Outcome enumerates resolution results.
type Outcome string

const (
	OutcomeResolved  Outcome = "resolved"
	OutcomeAmbiguous Outcome = "ambiguous"
	OutcomeUnknown   Outcome = "unknown"
)

// Candidate is one possible match.
type Candidate struct {
	Contact ports.Contact
	Score   int
	Reason  string
}

// Result of resolving one mention.
type Result struct {
	Outcome    Outcome
	Contact    *ports.Contact
	Candidates []Candidate
	// Relation is set when the mention was a relationship word.
	Relation string
}

// Space is the context a resolver works in.
type Space struct {
	Contacts []ports.Contact
	// MeContactID is the caller's own contact in the Space (may be empty).
	MeContactID string
	// RelationsOf returns the relationship edges of a contact; may be nil.
	RelationsOf func(contactID string) []ports.Relation
}

// relationship words → (role of the target towards me, required gender)
type relationWord struct {
	role   string
	gender string
}

var relationWords = map[string]relationWord{
	"mum": {"parent", "female"}, "mom": {"parent", "female"}, "mother": {"parent", "female"}, "mummy": {"parent", "female"}, "mommy": {"parent", "female"},
	"мама": {"parent", "female"}, "маме": {"parent", "female"}, "мамы": {"parent", "female"}, "маму": {"parent", "female"}, "мать": {"parent", "female"},
	"dad": {"parent", "male"}, "father": {"parent", "male"}, "daddy": {"parent", "male"},
	"папа": {"parent", "male"}, "папе": {"parent", "male"}, "папы": {"parent", "male"}, "папу": {"parent", "male"}, "отец": {"parent", "male"},
	"wife": {"spouse", "female"}, "жена": {"spouse", "female"}, "жене": {"spouse", "female"},
	"husband": {"spouse", "male"}, "муж": {"spouse", "male"}, "мужу": {"spouse", "male"},
	"son": {"child", "male"}, "сын": {"child", "male"}, "сыну": {"child", "male"},
	"daughter": {"child", "female"}, "дочь": {"child", "female"}, "дочери": {"child", "female"}, "дочке": {"child", "female"},
	"me": {"self", ""}, "myself": {"self", ""}, "i": {"self", ""}, "я": {"self", ""}, "мне": {"self", ""}, "себе": {"self", ""},
}

// Resolve resolves one mention. relation may be supplied explicitly by the
// agent (mother, father, spouse, child, self) and overrides detection.
func Resolve(space Space, mention, relation string) Result {
	raw := strings.ToLower(strings.TrimSpace(mention))
	for _, p := range []string{"my ", "моя ", "мой ", "моей ", "моему ", "моего "} {
		raw = strings.TrimPrefix(raw, p)
	}
	m := normalize(raw)
	if relation == "" {
		if rw, ok := relationWords[raw]; ok {
			return resolveRelation(space, rw)
		}
		if rw, ok := relationWords[m]; ok {
			return resolveRelation(space, rw)
		}
	} else {
		if rw, ok := relationFromExplicit(relation); ok {
			return resolveRelation(space, rw)
		}
	}
	if m == "" {
		return Result{Outcome: OutcomeUnknown}
	}
	var cands []Candidate
	for _, c := range space.Contacts {
		if c.Type != "" && c.Type != "person" {
			continue
		}
		if score, reason := matchScore(c, m); score > 0 {
			cands = append(cands, Candidate{Contact: c, Score: score, Reason: reason})
		}
	}
	return pick(cands)
}

func relationFromExplicit(relation string) (relationWord, bool) {
	switch strings.ToLower(strings.TrimSpace(relation)) {
	case "mother", "mum", "mom":
		return relationWord{"parent", "female"}, true
	case "father", "dad":
		return relationWord{"parent", "male"}, true
	case "parent":
		return relationWord{"parent", ""}, true
	case "spouse", "partner":
		return relationWord{"spouse", ""}, true
	case "wife":
		return relationWord{"spouse", "female"}, true
	case "husband":
		return relationWord{"spouse", "male"}, true
	case "child":
		return relationWord{"child", ""}, true
	case "son":
		return relationWord{"child", "male"}, true
	case "daughter":
		return relationWord{"child", "female"}, true
	case "self", "me":
		return relationWord{"self", ""}, true
	}
	return relationWord{}, false
}

func resolveRelation(space Space, rw relationWord) Result {
	res := Result{Relation: rw.role}
	if rw.role == "self" {
		if c := contactByID(space.Contacts, space.MeContactID); c != nil {
			res.Outcome, res.Contact = OutcomeResolved, c
			return res
		}
		res.Outcome = OutcomeUnknown
		return res
	}
	var cands []Candidate
	if space.MeContactID != "" && space.RelationsOf != nil {
		for _, rel := range space.RelationsOf(space.MeContactID) {
			if !hasRole(rel.Roles, rw.role) {
				continue
			}
			c := contactByID(space.Contacts, rel.ContactID)
			if c == nil || !genderMatches(c.Gender, rw.gender) {
				continue
			}
			cands = append(cands, Candidate{Contact: *c, Score: 3, Reason: "relationship:" + rw.role})
		}
	}
	if len(cands) == 0 {
		// Fall back to the legacy RelatedAs label on briefs (e.g. "parent").
		for _, c := range space.Contacts {
			if c.ID == space.MeContactID || !strings.EqualFold(c.RelatedAs, rw.role) {
				continue
			}
			if genderMatches(c.Gender, rw.gender) {
				cands = append(cands, Candidate{Contact: c, Score: 2, Reason: "relatedAs:" + rw.role})
			}
		}
	}
	out := pick(cands)
	out.Relation = rw.role
	return out
}

func pick(cands []Candidate) Result {
	if len(cands) == 0 {
		return Result{Outcome: OutcomeUnknown}
	}
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].Score > cands[j].Score })
	best := cands[0].Score
	var top []Candidate
	for _, c := range cands {
		if c.Score == best {
			top = append(top, c)
		}
	}
	if len(top) == 1 {
		c := top[0].Contact
		return Result{Outcome: OutcomeResolved, Contact: &c, Candidates: cands}
	}
	return Result{Outcome: OutcomeAmbiguous, Candidates: top}
}

// matchScore: 4 exact name, 3 diminutive/canonical equivalence, 2 declension
// stem, 1 prefix of full name.
func matchScore(c ports.Contact, m string) (int, string) {
	names := []string{c.First, c.Nick, c.Full, c.Title, c.Last}
	canonM := canonicalName(m)
	for _, n := range names {
		nn := normalize(n)
		if nn == "" {
			continue
		}
		if nn == m {
			return 4, "exact"
		}
		if canonicalName(nn) == canonM && canonM != "" {
			return 3, "nickname"
		}
	}
	for _, n := range names {
		nn := normalize(n)
		if nn == "" {
			continue
		}
		if stemMatch(nn, m) {
			return 2, "stem"
		}
	}
	full := normalize(c.Full)
	if full != "" && len(m) >= 3 && strings.HasPrefix(full, m) {
		return 1, "prefix"
	}
	return 0, ""
}

// stemMatch reports whether mention is a declined/short form of name:
// "василисе" ~ "василиса", "вани" ~ "ваня", "alicy" ~ "alice".
func stemMatch(name, mention string) bool {
	if len([]rune(mention)) < 3 || len([]rune(name)) < 3 {
		return false
	}
	ns, ms := stem(name), stem(mention)
	if ns == "" || ms == "" {
		return false
	}
	if ns == ms {
		return true
	}
	// allow one trailing consonant/vowel difference ("ван" vs "вани")
	shorter, longer := ns, ms
	if len(shorter) > len(longer) {
		shorter, longer = longer, shorter
	}
	return len([]rune(shorter)) >= 3 && strings.HasPrefix(longer, shorter) && len([]rune(longer))-len([]rune(shorter)) <= 1
}

// stem strips a trailing vowel/soft sign run (Russian case endings and
// English -a/-e/-y) after transliteration.
func stem(s string) string {
	r := []rune(s)
	for len(r) > 2 {
		last := r[len(r)-1]
		if strings.ContainsRune("aeiouy'", last) {
			r = r[:len(r)-1]
			continue
		}
		break
	}
	return string(r)
}

// diminutives map short/pet names to a canonical form (transliterated).
var diminutives = map[string]string{
	"vanya": "ivan", "vanka": "ivan", "vanechka": "ivan", "ivanushka": "ivan", "john": "ivan",
	"vasya": "vasily", "vasilisa": "vasilisa", "vasilisochka": "vasilisa", "lisa": "vasilisa",
	"sasha": "alexander", "shura": "alexander", "alex": "alexander", "alexandra": "alexander",
	"masha": "maria", "mashenka": "maria", "mary": "maria",
	"dasha": "daria", "katya": "ekaterina", "kate": "ekaterina", "katerina": "ekaterina",
	"kolya": "nikolai", "nikolay": "nikolai", "nick": "nikolai",
	"misha": "mikhail", "michael": "mikhail", "mike": "mikhail",
	"lena": "elena", "helen": "elena", "natasha": "natalia", "natalya": "natalia",
	"tanya": "tatiana", "tatyana": "tatiana", "dima": "dmitry", "dmitriy": "dmitry", "dmitri": "dmitry",
	"petya": "petr", "peter": "petr", "pyotr": "petr", "sveta": "svetlana", "olya": "olga",
	"anya": "anna", "ann": "anna", "nastya": "anastasia", "vova": "vladimir", "volodya": "vladimir",
	"seryozha": "sergey", "sergei": "sergey", "zhenya": "evgeny", "eugene": "evgeny",
	"alisa": "alice", "alisochka": "alice", "liza": "elizaveta", "elizabeth": "elizaveta",
	"andrey": "andrei", "andrew": "andrei", "andryusha": "andrei",
	"max": "maxim", "maksim": "maxim", "lyosha": "alexey", "alexei": "alexey", "lesha": "alexey",
}

func canonicalName(n string) string {
	s := stem(n)
	for k, v := range diminutives {
		if stem(k) == s || k == n {
			return v
		}
	}
	if v, ok := diminutives[n]; ok {
		return v
	}
	return n
}

func genderMatches(actual, wanted string) bool {
	if wanted == "" || actual == "" {
		return true
	}
	return strings.EqualFold(actual, wanted)
}

func hasRole(roles []string, role string) bool {
	for _, r := range roles {
		if strings.EqualFold(r, role) {
			return true
		}
	}
	return false
}

func contactByID(contacts []ports.Contact, id string) *ports.Contact {
	if id == "" {
		return nil
	}
	for i := range contacts {
		if contacts[i].ID == id {
			return &contacts[i]
		}
	}
	return nil
}

// normalize lowercases, trims and transliterates Cyrillic to Latin so
// "Василиса" and "Vasilisa" compare equal.
func normalize(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if t, ok := translit[r]; ok {
			b.WriteString(t)
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' || r == '-' || r == '\'' {
			b.WriteRune(r)
		}
	}
	out := strings.Join(strings.Fields(b.String()), " ")
	// Common Latin spelling variants collapse to one form.
	out = strings.NewReplacer("ks", "x", "ph", "f", "kh", "h", "iy", "y", "ii", "i").Replace(out)
	return out
}

var translit = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ё': "e", 'ж': "zh", 'з': "z", 'и': "i",
	'й': "y", 'к': "k", 'л': "l", 'м': "m", 'н': "n", 'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t",
	'у': "u", 'ф': "f", 'х': "h", 'ц': "ts", 'ч': "ch", 'ш': "sh", 'щ': "sch", 'ъ': "", 'ы': "y", 'ь': "",
	'э': "e", 'ю': "yu", 'я': "ya",
}

// Normalize is exported for callers that need the same comparison form
// (e.g. matching activity titles).
func Normalize(s string) string { return normalize(s) }

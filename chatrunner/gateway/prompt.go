package gateway

import (
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/sneat-co/sneat-ai-backend/actionspec"
	"github.com/sneat-co/sneat-ai-backend/dbo4sneatai"
	"github.com/sneat-co/sneat-ai-backend/dto4sneatai"
	"github.com/sneat-co/sneat-ai-backend/ports"
	"github.com/sneat-co/sneat-ai-backend/semlint"
	"github.com/sneat-co/sneat-core-modules/aigateway"
)

// prompt is one model call: the system text and the message turns.
type prompt struct {
	System   string
	Messages []aigateway.Message
}

// output is the JSON contract the model must follow: exactly one of
// semantic, query or reply.
type output struct {
	Semantic *actionspec.Semantic `json:"semantic,omitempty"`
	Query    *queryOutput         `json:"query,omitempty"`
	Reply    string               `json:"reply,omitempty"`
	Language string               `json:"language,omitempty"`
}

// queryOutput mirrors dto4sneatai.QueryRequest without the space.
type queryOutput struct {
	Contacts []actionspec.ContactRef `json:"contacts,omitempty"`
	Before   *actionspec.DateRef     `json:"before,omitempty"`
	ListID   string                  `json:"listID,omitempty"`
}

const contractText = `You are the Sneat.ai assistant for a family Space. You turn the user's message into a JSON object and nothing else: no prose, no markdown fences.

Output exactly one of these shapes:
1. {"semantic": <Semantic>, "language": "en|ru"} when the user states something to do: buy something, schedule or amend an activity or appointment, record a birthday. If a draft is open (see DRAFT below) and the message answers its question or corrects it, output only the fields that change, as a patch (same shape, omit everything else).
2. {"query": {"contacts": [{"mention": "..."}], "before": {...}, "listID": "..."}, "language": "..."} when the user asks what they need to buy / what is on a list / what is planned.
3. {"reply": "...", "language": "..."} for anything else (greetings, thanks, questions you cannot map). Reply briefly in the user's language.

Rules:
- Never invent contact ids: put people exactly as the user wrote them in "mention" (names, nicknames, Мама, Dad); the server resolves them.
- Keep the user's original words in "text" fields and set their "language". Keep several objects or people as separate entries; keep grouping as stated.
- Do not resolve dates yourself; pass weekday/relative words in the DateRef fields (weekday, relative, date only if the user gave a date). Times as HH:MM 24h when unambiguous.
- Do not ask questions and do not decide whether something is missing: the server validates and asks. Output the best candidate from what was said.
- "language" is the language of the user's message: "ru" if it is mostly Cyrillic, else "en".`

// buildPrompt assembles the system text (contract, schema, Space context,
// open draft) and the conversation turns.
func buildPrompt(sc dto4sneatai.ContextResponse, request ports.ChatTurnRequest, history []dto4sneatai.ChatMessage, draft *openDraft) prompt {
	var b strings.Builder
	b.WriteString(contractText)
	b.WriteString("\n\nSEMANTIC SCHEMA (JSON):\n")
	schema, _ := json.Marshal(actionspec.CurrentSchema(), jsonv1.DefaultOptionsV1())
	b.Write(schema)
	b.WriteString("\n\nSPACE CONTEXT:\n")
	fmt.Fprintf(&b, "today=%s weekday=%s now=%s timezone=%s\n", sc.Today, sc.Weekday, sc.Now, sc.Space.Timezone)
	if sc.Me != nil {
		fmt.Fprintf(&b, "me: %s\n", contactLine(*sc.Me))
	}
	if len(sc.Contacts) > 0 {
		b.WriteString("contacts:\n")
		for _, c := range sc.Contacts {
			b.WriteString("- " + contactLine(c) + "\n")
		}
	}
	if len(sc.Lists) > 0 {
		b.WriteString("lists:\n")
		for _, l := range sc.Lists {
			fmt.Fprintf(&b, "- %s: %s (%d items)\n", l.ID, l.Title, l.Count)
		}
	}
	if len(sc.Happenings) > 0 {
		b.WriteString("happenings:\n")
		for _, h := range sc.Happenings {
			fmt.Fprintf(&b, "- %s: %s [%s]\n", h.ID, h.Title, h.Type)
		}
	}
	if draft != nil {
		b.WriteString("\nDRAFT (open action " + draft.ActionID + ", still needs input):\n")
		sem, _ := json.Marshal(draft.Semantic, jsonv1.DefaultOptionsV1())
		b.Write(sem)
		if draft.Question != "" {
			b.WriteString("\nThe assistant last asked: " + draft.Question)
		}
		b.WriteString("\nIf the user's message answers this, output a patch for the open draft; if it is a new, unrelated request, output a full semantic with its kind.")
	}

	messages := make([]aigateway.Message, 0, len(history)+1)
	for _, m := range history {
		role := aigateway.RoleUser
		if m.Role == string(dbo4sneatai.RoleAssistant) {
			role = aigateway.RoleAssistant
		}
		text := strings.TrimSpace(m.Text)
		if text == "" {
			continue
		}
		if len(messages) > 0 && messages[len(messages)-1].Role == role {
			messages[len(messages)-1].Text += "\n" + text
			continue
		}
		messages = append(messages, aigateway.Message{Role: role, Text: text})
	}
	if len(messages) > 0 && messages[0].Role == aigateway.RoleAssistant {
		messages = messages[1:]
	}
	if len(messages) > 0 && messages[len(messages)-1].Role == aigateway.RoleUser {
		messages[len(messages)-1].Text += "\n" + request.Text
	} else {
		messages = append(messages, aigateway.Message{Role: aigateway.RoleUser, Text: request.Text})
	}
	return prompt{System: b.String(), Messages: messages}
}

func contactLine(c ports.Contact) string {
	name := c.Title
	if name == "" {
		name = strings.TrimSpace(c.First + " " + c.Last)
	}
	s := c.ID + ": " + name
	if c.Nick != "" {
		s += " (" + c.Nick + ")"
	}
	if c.Type != "" && c.Type != "person" {
		s += " [" + c.Type + "]"
	}
	return s
}

// parseOutput extracts the JSON object from the model's text. Models do
// not all follow the wrapper contract: some return the Semantic object
// itself (with "kind"/"operations"/"schedule"/"birthday" at the top level),
// wrap it in fences, or prefix reasoning in <think> tags; all are accepted.
func parseOutput(text string) (output, error) {
	var out output
	text = stripThinking(strings.TrimSpace(text))
	if i := strings.Index(text, "{"); i >= 0 {
		if j := strings.LastIndex(text, "}"); j > i {
			text = text[i : j+1]
		}
	}
	if text == "" || !strings.HasPrefix(text, "{") {
		return out, errors.New("model output is not a JSON object")
	}
	if err := json.Unmarshal([]byte(text), &out, jsonv1.DefaultOptionsV1()); err != nil {
		return out, fmt.Errorf("model output: %w", err)
	}
	if out.Semantic == nil && out.Query == nil && strings.TrimSpace(out.Reply) == "" {
		// Bare Semantic object?
		var probe map[string]jsonv1.RawMessage
		if json.Unmarshal([]byte(text), &probe, jsonv1.DefaultOptionsV1()) == nil && hasAny(probe, "kind", "operations", "schedule", "birthday") {
			delete(probe, "language")
			raw, _ := json.Marshal(probe, jsonv1.DefaultOptionsV1())
			if sem, err := actionspec.ParseSemantic(raw); err == nil {
				out.Semantic = &sem
			} else {
				return out, fmt.Errorf("model output: %w", err)
			}
		}
	}
	if out.Semantic != nil {
		if out.Semantic.Kind == "" {
			out.Semantic.Kind = out.Semantic.InferKind()
		}
	}
	if out.Semantic == nil && out.Query == nil && strings.TrimSpace(out.Reply) == "" {
		return out, errors.New("model output has no semantic, query or reply")
	}
	return out, nil
}

func hasAny(m map[string]jsonv1.RawMessage, keys ...string) bool {
	for _, k := range keys {
		if _, ok := m[k]; ok {
			return true
		}
	}
	return false
}

// stripThinking removes a leading <think>…</think> block some models emit.
func stripThinking(text string) string {
	for {
		start := strings.Index(text, "<think>")
		if start < 0 {
			return text
		}
		end := strings.Index(text[start:], "</think>")
		if end < 0 {
			return strings.TrimSpace(text[:start])
		}
		text = strings.TrimSpace(text[:start] + text[start+end+len("</think>"):])
	}
}

// questionText joins the validator's questions into one reply.
func questionText(questions []semlint.Question, lang string) string {
	var parts []string
	for _, q := range questions {
		if strings.TrimSpace(q.Text) != "" {
			parts = append(parts, q.Text)
		}
	}
	if len(parts) == 0 {
		if lang == "ru" {
			return "Уточните, пожалуйста, детали."
		}
		return "Could you give me a bit more detail?"
	}
	return strings.Join(parts, " ")
}

func doneText(lang string) string {
	if lang == "ru" {
		return "Готово."
	}
	return "Done."
}

// renderQuery formats a query result as a short list. names maps contact
// ids to display names; the "(for …)" suffix is skipped when the item title
// already names the contact.
func renderQuery(result dto4sneatai.QueryResponse, lang string, names map[string]string) string {
	ru := lang == "ru"
	if len(result.Items) == 0 && len(result.Happenings) == 0 {
		if len(result.Questions) > 0 {
			return questionText(result.Questions, lang)
		}
		if ru {
			return "Ничего не найдено."
		}
		return "Nothing found."
	}
	var b strings.Builder
	if len(result.Items) > 0 {
		if ru {
			b.WriteString("Нужно купить:\n")
		} else {
			b.WriteString("To buy:\n")
		}
		for _, item := range result.Items {
			line := "- " + item.Item.Title
			if who := displayNames(item.Contacts, names, item.Item.Title); len(who) > 0 {
				if ru {
					line += " (для " + strings.Join(who, ", ") + ")"
				} else {
					line += " (for " + strings.Join(who, ", ") + ")"
				}
			}
			if item.Deadline != "" {
				if ru {
					line += ", до " + item.Deadline
				} else {
					line += ", by " + item.Deadline
				}
			}
			b.WriteString(line + "\n")
		}
	}
	if len(result.Happenings) > 0 {
		if ru {
			b.WriteString("Запланировано:\n")
		} else {
			b.WriteString("Planned:\n")
		}
		for _, h := range result.Happenings {
			line := "- " + h.Happening.Title
			if h.Next != "" {
				line += " (" + h.Next + ")"
			}
			b.WriteString(line + "\n")
		}
	}
	links := map[string]bool{}
	for _, item := range result.Items {
		if item.Link != "" && !links[item.Link] {
			links[item.Link] = true
			b.WriteString(item.Link + "\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// displayNames resolves contact ids to names, dropping those the title
// already mentions.
func displayNames(ids []string, names map[string]string, title string) []string {
	var out []string
	lower := strings.ToLower(title)
	for _, id := range ids {
		name := names[id]
		if name == "" {
			name = id
		}
		if strings.Contains(lower, strings.ToLower(name)) {
			continue
		}
		out = append(out, name)
	}
	return out
}

// detectLanguage is a fallback when the model omits "language".
func detectLanguage(text string) string {
	for _, r := range text {
		if unicode.Is(unicode.Cyrillic, r) {
			return "ru"
		}
	}
	return "en"
}

// Package i18n4sneatai holds the English and Russian wording of validator
// questions and summaries. Structure is language-independent; only these
// strings differ per language.
package i18n4sneatai

import (
	"fmt"
	"strings"
)

// Lang codes supported for responses.
const (
	EN = "en"
	RU = "ru"
)

// KeyOccurrenceEditsPaused is the message key shown to chat users when
// Calendar occurrence edits are temporarily paused and the calendar was not changed.
const KeyOccurrenceEditsPaused = "err.occurrence_edits_paused"

// Pick returns the response language: message language when clear, then the
// user's preference, then the Space default, then English.
func Pick(messageLang, userLang, spaceLang string) string {
	for _, l := range []string{messageLang, userLang, spaceLang} {
		switch norm(l) {
		case EN:
			return EN
		case RU:
			return RU
		}
	}
	return EN
}

func norm(l string) string {
	l = strings.ToLower(strings.TrimSpace(l))
	if i := strings.IndexAny(l, "-_"); i > 0 {
		l = l[:i]
	}
	return l
}

// Weekday returns the weekday name for a code, in the given case:
// "nom" (Friday / пятница) or "acc" (on Friday / в пятницу).
func Weekday(lang, code, grammaticalCase string) string {
	en := map[string]string{"mo": "Monday", "tu": "Tuesday", "we": "Wednesday", "th": "Thursday", "fr": "Friday", "sa": "Saturday", "su": "Sunday"}
	ruNom := map[string]string{"mo": "понедельник", "tu": "вторник", "we": "среда", "th": "четверг", "fr": "пятница", "sa": "суббота", "su": "воскресенье"}
	ruAcc := map[string]string{"mo": "в понедельник", "tu": "во вторник", "we": "в среду", "th": "в четверг", "fr": "в пятницу", "sa": "в субботу", "su": "в воскресенье"}
	ruEvery := map[string]string{"mo": "каждый понедельник", "tu": "каждый вторник", "we": "каждую среду", "th": "каждый четверг", "fr": "каждую пятницу", "sa": "каждую субботу", "su": "каждое воскресенье"}
	switch lang {
	case RU:
		switch grammaticalCase {
		case "acc":
			return ruAcc[code]
		case "every":
			return ruEvery[code]
		}
		return ruNom[code]
	}
	switch grammaticalCase {
	case "acc":
		return "on " + en[code]
	case "every":
		return "every " + en[code]
	}
	return en[code]
}

// T returns a template by key for lang, falling back to English.
func T(lang, key string, args ...any) string {
	table := en
	if lang == RU {
		table = ru
	}
	tpl, ok := table[key]
	if !ok {
		tpl = en[key]
	}
	if tpl == "" {
		return key
	}
	return fmt.Sprintf(tpl, args...)
}

var en = map[string]string{
	"ask.contact.ambiguous":      "Which %s do you mean: %s?",
	"ask.contact.unknown":        "I don't know anyone called %s in this space. Who do you mean?",
	"ask.contact.unknown.create": "I don't know anyone called %s in this space. Should I add them as a new contact, or did you mean someone else?",
	"ask.schedule.time":          "What time is %s %s?",
	"ask.schedule.repeats":       "Is %s %s every week or just this once?",
	"ask.schedule.time_repeats":  "What time is %s %s, and is it every week or just this once?",
	"ask.schedule.who":           "Who is %s for?",
	"ask.schedule.who_time":      "Who is %s for, and what time %s?",
	"ask.schedule.activity":      "What is the activity or appointment?",
	"ask.schedule.when":          "When is %s?",
	"ask.buy.objects":            "What should be bought?",
	"ask.birthday.date":          "When is %s's birthday?",
	"ask.birthday.year":          "Do you know %s's birth year? (optional)",
	"ask.date.unparsed":          "I could not understand the date %q. Which date do you mean?",
	"ask.duplicate.happening":    "%s already has %s in the calendar. Add another one anyway?",
	"warn.time.assumed":          "I read %q as %s (afternoon). Say if it should be the morning.",
	"info.duplicate.item":        "%q is already on the list; it will not be duplicated.",
	"info.list.default":          "Items go to the %s list.",
	"err.kind":                   "Action kind is missing or unknown.",
	"err.weekday":                "Unknown weekday %q.",
	"err.date":                   "Invalid date %q; use YYYY-MM-DD.",
	"err.time":                   "%s",
	"err.slot.key":               "A slot needs a weekday or a date.",
	"err.exception.slot":         "There is no %s slot to make an exception for.",
	"err.exception.cancel":       "Cancelling a single occurrence is not supported yet; I can move it to another time or you can cancel it in the calendar.",
	KeyOccurrenceEditsPaused:     "Edits to individual calendar dates are briefly paused, so nothing was changed in the calendar. Please try again soon.",
	"err.deadline.anchor":        "Could not resolve the deadline: %s.",
	"summary.buy":                "Add %s to %s",
	"summary.clear":              "Remove every item from %s",
	"err.clear.one":              "I can only clear one list at a time.",
	"err.clear.objects":          "Clearing a list removes everything in it; to remove one item, open the list.",
	"done.clear":                 "%s is empty now — removed %s.",
	"done.clear.more":            "%d more",
	"done.clear.already":         "%s was already empty.",
	"done.buy":                   "%s has been added to the %s to-buy list.",
	"done.buy.many":              "%s have been added to the %s to-buy list.",
	"done.buy.recent":            "Last to buy:\n%s",
	"summary.buy.for":            "Add %s for %s to %s",
	"summary.buy.by":             " by %s",
	"summary.schedule.once":      "%s %s at %s",
	"summary.schedule.weekly":    "%s %s at %s",
	"summary.schedule":           "Create %s: %s",
	"summary.schedule.for":       "Create %s for %s: %s",
	"summary.birthday":           "%s's birthday on %s",
	"summary.amend.slot":         "Change %s to %s",
	"summary.amend.cancel":       "Cancel %s on %s",
	"summary.amend.move":         "Move %s on %s to %s",
	"title.for":                  "%s for %s",
	"title.birthday":             "%s's birthday",
	"and":                        " and ",
}

var ru = map[string]string{
	"ask.contact.ambiguous":      "Кого вы имеете в виду под «%s»: %s?",
	"ask.contact.unknown":        "Я не знаю никого по имени «%s» в этом пространстве. Кого вы имеете в виду?",
	"ask.contact.unknown.create": "Я не знаю никого по имени «%s» в этом пространстве. Добавить как новый контакт или вы имели в виду кого-то другого?",
	"ask.schedule.time":          "Во сколько %s %s?",
	"ask.schedule.repeats":       "%s %s — каждую неделю или только один раз?",
	"ask.schedule.time_repeats":  "Во сколько %s %s, и это каждую неделю или только один раз?",
	"ask.schedule.who":           "Для кого %s?",
	"ask.schedule.who_time":      "Для кого %s и во сколько %s?",
	"ask.schedule.activity":      "Что за занятие или приём?",
	"ask.schedule.when":          "Когда %s?",
	"ask.buy.objects":            "Что нужно купить?",
	"ask.birthday.date":          "Когда день рождения у %s?",
	"ask.birthday.year":          "Знаете год рождения %s? (необязательно)",
	"ask.date.unparsed":          "Не понял дату «%s». Какую дату вы имеете в виду?",
	"ask.duplicate.happening":    "У %s уже есть «%s» в календаре. Всё равно добавить ещё?",
	"warn.time.assumed":          "Я понял «%s» как %s (после полудня). Скажите, если это утро.",
	"info.duplicate.item":        "«%s» уже есть в списке; дублировать не буду.",
	"info.list.default":          "Покупки попадут в список «%s».",
	"err.kind":                   "Тип действия не указан или неизвестен.",
	"err.weekday":                "Неизвестный день недели «%s».",
	"err.date":                   "Неверная дата «%s»; используйте ГГГГ-ММ-ДД.",
	"err.time":                   "%s",
	"err.slot.key":               "Для слота нужен день недели или дата.",
	"err.exception.slot":         "Нет слота «%s», для которого сделать исключение.",
	"err.exception.cancel":       "Отмена одного занятия пока не поддерживается; могу перенести его на другое время, либо отмените его в календаре.",
	KeyOccurrenceEditsPaused:     "Изменения отдельных дат в календаре временно приостановлены, поэтому в календаре ничего не изменилось. Пожалуйста, попробуйте чуть позже.",
	"err.deadline.anchor":        "Не удалось определить срок: %s.",
	"summary.buy":                "Добавить %s в %s",
	"summary.clear":              "Удалить всё из «%s»",
	"err.clear.one":              "Могу очистить только один список за раз.",
	"err.clear.objects":          "Очистка удаляет весь список; чтобы убрать одну позицию, откройте список.",
	"done.clear":                 "Список «%s» теперь пуст — удалено: %s.",
	"done.clear.more":            "ещё %d",
	"done.clear.already":         "Список «%s» и так был пуст.",
	"done.buy":                   "%s добавлен в список покупок «%s».",
	"done.buy.many":              "%s добавлены в список покупок «%s».",
	"done.buy.recent":            "Последние к покупке:\n%s",
	"summary.buy.for":            "Добавить %s для %s в %s",
	"summary.buy.by":             " до %s",
	"summary.schedule.once":      "%s %s в %s",
	"summary.schedule.weekly":    "%s %s в %s",
	"summary.schedule":           "Создать «%s»: %s",
	"summary.schedule.for":       "Создать «%s» для %s: %s",
	"summary.birthday":           "День рождения %s — %s",
	"summary.amend.slot":         "Изменить %s на %s",
	"summary.amend.cancel":       "Отменить %s %s",
	"summary.amend.move":         "Перенести %s %s на %s",
	"title.for":                  "%s для %s",
	"title.birthday":             "День рождения: %s",
	"and":                        " и ",
}

// Join joins names with commas and a localized "and".
func Join(lang string, items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	}
	return strings.Join(items[:len(items)-1], ", ") + T(lang, "and") + items[len(items)-1]
}

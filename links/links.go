// Package links builds Sneat UI deep links for committed entities. It reuses
// the product's normal routes (no AI-only URLs).
package links

import (
	"fmt"
	"strings"
)

// DefaultAppBaseURL is the production Sneat app host.
const DefaultAppBaseURL = "https://sneat.app"

// Builder builds URLs for one app host.
type Builder struct {
	BaseURL string
}

// New returns a Builder; an empty base falls back to DefaultAppBaseURL.
func New(baseURL string) Builder {
	if baseURL == "" {
		baseURL = DefaultAppBaseURL
	}
	return Builder{BaseURL: strings.TrimRight(baseURL, "/")}
}

func (b Builder) space(spaceType, spaceID string) string {
	if spaceType == "" {
		spaceType = "family"
	}
	return fmt.Sprintf("%s/space/%s/%s", b.BaseURL, spaceType, spaceID)
}

// List returns the list page: /space/{type}/{id}/list/{listType}/{listID}.
// listKey is "buy!groceries" → listType "buy", listID "groceries".
func (b Builder) List(spaceType, spaceID, listKey string) string {
	listType, listID := SplitListKey(listKey)
	return fmt.Sprintf("%s/list/%s/%s", b.space(spaceType, spaceID), listType, listID)
}

// Lists returns the lists index page.
func (b Builder) Lists(spaceType, spaceID string) string {
	return b.space(spaceType, spaceID) + "/lists"
}

// Happening returns the happening page (single and recurring share it).
func (b Builder) Happening(spaceType, spaceID, happeningID string) string {
	return fmt.Sprintf("%s/happening/%s", b.space(spaceType, spaceID), happeningID)
}

// Calendar returns the calendar page.
func (b Builder) Calendar(spaceType, spaceID string) string {
	return b.space(spaceType, spaceID) + "/calendar"
}

// Contact returns the contact page.
func (b Builder) Contact(spaceType, spaceID, contactID string) string {
	return fmt.Sprintf("%s/contact/%s", b.space(spaceType, spaceID), contactID)
}

// SplitListKey splits "buy!groceries" into ("buy", "groceries").
func SplitListKey(listKey string) (listType, listID string) {
	if i := strings.Index(listKey, "!"); i > 0 {
		return listKey[:i], listKey[i+1:]
	}
	return "buy", listKey
}

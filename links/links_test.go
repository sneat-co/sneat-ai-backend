package links

import (
	"testing"
)

func TestBuilder_Comprehensive(t *testing.T) {
	// Default base URL
	bDefault := New("")
	if bDefault.BaseURL != DefaultAppBaseURL {
		t.Fatalf("expected %s, got %s", DefaultAppBaseURL, bDefault.BaseURL)
	}

	// Custom base URL with trailing slash
	b := New("https://custom.app/")
	if b.BaseURL != "https://custom.app" {
		t.Fatalf("expected https://custom.app, got %s", b.BaseURL)
	}

	// Default spaceType fallback
	contactLinkDef := b.Contact("", "s1", "c1")
	if contactLinkDef != "https://custom.app/space/family/s1/contact/c1" {
		t.Fatalf("unexpected link: %s", contactLinkDef)
	}

	// Custom spaceType
	contactLink := b.Contact("group", "s1", "c1")
	if contactLink != "https://custom.app/space/group/s1/contact/c1" {
		t.Fatalf("unexpected link: %s", contactLink)
	}

	// List
	listLink := b.List("family", "s1", "buy!groceries")
	if listLink != "https://custom.app/space/family/s1/list/buy/groceries" {
		t.Fatalf("unexpected link: %s", listLink)
	}

	// Lists
	listsLink := b.Lists("family", "s1")
	if listsLink != "https://custom.app/space/family/s1/lists" {
		t.Fatalf("unexpected link: %s", listsLink)
	}

	// Happening
	happeningLink := b.Happening("family", "s1", "h1")
	if happeningLink != "https://custom.app/space/family/s1/happening/h1" {
		t.Fatalf("unexpected link: %s", happeningLink)
	}

	// Calendar
	calendarLink := b.Calendar("family", "s1")
	if calendarLink != "https://custom.app/space/family/s1/calendar" {
		t.Fatalf("unexpected link: %s", calendarLink)
	}
}

func TestSplitListKey(t *testing.T) {
	tests := []struct {
		key      string
		wantType string
		wantID   string
	}{
		{key: "todo!tasks", wantType: "todo", wantID: "tasks"},
		{key: "groceries", wantType: "buy", wantID: "groceries"},
		{key: "!groceries", wantType: "buy", wantID: "!groceries"},
	}

	for _, tt := range tests {
		gotType, gotID := SplitListKey(tt.key)
		if gotType != tt.wantType || gotID != tt.wantID {
			t.Errorf("SplitListKey(%q) = (%q, %q), want (%q, %q)", tt.key, gotType, gotID, tt.wantType, tt.wantID)
		}
	}
}

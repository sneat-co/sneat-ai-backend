package facade4sneatai

import (
	"strings"
	"testing"
	"time"

	"github.com/sneat-co/sneat-ai-backend/actionspec"
	"github.com/sneat-co/sneat-ai-backend/dbo4sneatai"
	"github.com/sneat-co/sneat-ai-backend/dto4sneatai"
	"github.com/sneat-co/sneat-ai-backend/ports"
	"github.com/sneat-co/sneat-ai-backend/semlint"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
)

func TestBuyCommitFailsWhenTheListCannotBeReadAfterAdding(t *testing.T) {
	ctx, _, _ := setup(t)
	sc := &spaceCtx{space: dbo4spaceus.NewSpaceEntry(spaceID), info: dto4sneatai.SpaceInfo{ID: string(spaceID)}}
	fp := &failPorts{fakePorts: *newFakePorts(), failGetList: true}
	f := New(ports.Ports{Lists: fp, Now: func() time.Time { return monday }}, nil, "", "")
	_, err := f.performCommit(ctx, sc, &dbo4sneatai.ActionDbo{}, semlint.Validation{
		CanCommit: true,
		Semantic: actionspec.Semantic{Kind: actionspec.KindBuy, Operations: []actionspec.Operation{
			{ListID: "buy!groceries", Objects: []actionspec.Text{{Text: "milk"}}},
		}},
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "read list buy!groceries") || !strings.Contains(err.Error(), "failed to get list") {
		t.Fatalf("expected a read-list error, got %v", err)
	}
}

func TestBuyDoneSummary(t *testing.T) {
	items := func(titles ...string) []ports.ListItem {
		out := make([]ports.ListItem, len(titles))
		for i, title := range titles {
			out[i] = ports.ListItem{ID: title, Title: title}
		}
		return out
	}

	t.Run("one item, list unknown", func(t *testing.T) {
		got := buyDoneSummary("en", "buy!groceries", nil, []string{"milk"})
		if !strings.Contains(got, "Milk") || !strings.Contains(got, "groceries") || strings.Contains(got, "\n") {
			t.Fatalf("summary = %q", got)
		}
	})

	t.Run("several items use the plural wording", func(t *testing.T) {
		got := buyDoneSummary("en", "buy!groceries", nil, []string{"milk", "bread"})
		if !strings.Contains(got, "Milk") || !strings.Contains(got, "Bread") {
			t.Fatalf("summary = %q", got)
		}
		if one := buyDoneSummary("en", "buy!groceries", nil, []string{"milk"}); got == one {
			t.Fatal("plural wording must differ from the singular")
		}
	})

	t.Run("lists the last three still-to-buy items", func(t *testing.T) {
		list := &ports.List{Items: append(items("a", "b", "c", "d", "e"),
			ports.ListItem{ID: "x", Title: "done one", Done: true},
			ports.ListItem{ID: "y", Title: "  "})}
		got := buyDoneSummary("en", "buy!groceries", list, []string{"e"})
		for _, want := range []string{"- c", "- d", "- e"} {
			if !strings.Contains(got, want) {
				t.Fatalf("summary %q lacks %q", got, want)
			}
		}
		for _, unwanted := range []string{"- a", "- b", "done one"} {
			if strings.Contains(got, unwanted) {
				t.Fatalf("summary %q must not contain %q", got, unwanted)
			}
		}
	})

	t.Run("fewer than three items are all shown", func(t *testing.T) {
		got := buyDoneSummary("en", "buy!groceries", &ports.List{Items: items("a", "b")}, []string{"b"})
		if !strings.Contains(got, "- a") || !strings.Contains(got, "- b") {
			t.Fatalf("summary = %q", got)
		}
	})

	t.Run("a list with nothing left to buy adds no list", func(t *testing.T) {
		list := &ports.List{Items: []ports.ListItem{{ID: "x", Title: "bought", Done: true}}}
		got := buyDoneSummary("en", "buy!groceries", list, []string{"milk"})
		if strings.Contains(got, "\n") {
			t.Fatalf("summary = %q", got)
		}
	})

	t.Run("russian", func(t *testing.T) {
		got := buyDoneSummary("ru", "buy!groceries", &ports.List{Items: items("хлеб")}, []string{"молоко"})
		if !strings.Contains(got, "Молоко") || !strings.Contains(got, "- хлеб") {
			t.Fatalf("summary = %q", got)
		}
	})
}

func TestBuyListLabel(t *testing.T) {
	cases := []struct {
		name   string
		listID string
		list   *ports.List
		want   string
	}{
		{"list title wins, lower-cased", "buy!groceries", &ports.List{ListBrief: ports.ListBrief{Title: "  Weekly Shop "}}, "weekly shop"},
		{"no list: the part after the bang", "buy!groceries", nil, "groceries"},
		{"title equal to the id falls back to the part after the bang", "buy!groceries", &ports.List{ListBrief: ports.ListBrief{Title: "buy!groceries"}}, "groceries"},
		{"id without a bang is used as is", "groceries", nil, "groceries"},
		{"id ending in a bang is used as is", "buy!", nil, "buy!"},
		{"id starting with a bang is used as is", "!x", nil, "!x"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := buyListLabel(c.listID, c.list); got != c.want {
				t.Fatalf("buyListLabel = %q, want %q", got, c.want)
			}
		})
	}
}

func TestFormatBuyItem(t *testing.T) {
	cases := []struct {
		item ports.ListItem
		want string
	}{
		{ports.ListItem{Title: " milk "}, "milk"},
		{ports.ListItem{Title: "milk", Quantity: 2, Unit: "L"}, "milk — 2L"},
		{ports.ListItem{Title: "milk", Quantity: 1.5, Unit: " l "}, "milk — 1.5l"},
		{ports.ListItem{Title: "eggs", Quantity: 6}, "eggs — 6"},
		{ports.ListItem{Title: "eggs", Quantity: -1, Unit: "x"}, "eggs"},
	}
	for _, c := range cases {
		if got := formatBuyItem(c.item); got != c.want {
			t.Errorf("formatBuyItem(%+v) = %q, want %q", c.item, got, c.want)
		}
	}
}

func TestSentenceCase(t *testing.T) {
	for in, want := range map[string]string{"milk 3L": "Milk 3L", "  bread ": "Bread", "молоко": "Молоко", "": "", "   ": ""} {
		if got := sentenceCase(in); got != want {
			t.Errorf("sentenceCase(%q) = %q, want %q", in, got, want)
		}
	}
}

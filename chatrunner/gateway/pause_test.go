package gateway

import (
	"context"
	"fmt"
	"testing"

	"github.com/sneat-co/sneat-ai-backend/dbo4sneatai"
	"github.com/sneat-co/sneat-ai-backend/dto4sneatai"
	"github.com/sneat-co/sneat-ai-backend/i18n4sneatai"
	"github.com/sneat-co/sneat-ai-backend/ports"
	"github.com/sneat-co/sneat-ai-backend/semlint"
)

func TestAC7_RunTurnOccurrenceEditsPausedReturnsTranslatedMessage(t *testing.T) {
	cases := []struct {
		name     string
		reqLang  string
		wantLang string
		text     string
	}{
		{
			name:     "english",
			reqLang:  "en",
			wantLang: i18n4sneatai.EN,
			text:     "Move this Saturday's basketball to 12pm",
		},
		{
			name:     "russian",
			reqLang:  "ru",
			wantLang: i18n4sneatai.RU,
			text:     "Перенеси баскетбол в эту субботу на 12",
		},
		{
			name:     "russian_locale",
			reqLang:  "ru-RU",
			wantLang: i18n4sneatai.RU,
			text:     "Перенеси баскетбол в эту субботу на 12",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := &errProtocol{
				fakeProtocol: fakeProtocol{
					create: dto4sneatai.ActionResponse{
						ActionID:   "act_paused1",
						Status:     dbo4sneatai.StatusValidated,
						Validation: semlint.Validation{CanCommit: true},
					},
				},
				commitErr: fmt.Errorf("paused: %w", ports.ErrOccurrenceEditsPaused),
			}
			client := &fakeClient{
				text: fmt.Sprintf(`{"semantic":{"kind":"schedule","schedule":{"activity":{"text":"basketball"},"slots":[{"weekday":"sa","time":"10:00","repeats":"weekly"}],"exceptions":[{"weekday":"sa","time":"12:00"}]}},"language":%q}`, tc.wantLang),
			}
			r := New(client, Options{Model: "test-model"})
			r.BindProtocol(p)

			req := turn(tc.text)
			req.Language = tc.reqLang
			got, err := r.RunTurn(context.Background(), req)
			if err != nil {
				t.Fatalf("expected graceful translated reply, got error: %v", err)
			}
			want := i18n4sneatai.T(tc.wantLang, i18n4sneatai.KeyOccurrenceEditsPaused)
			if got.Reply != want {
				t.Fatalf("reply = %q, want %q", got.Reply, want)
			}
			if len(got.Links) != 0 {
				t.Fatalf("expected no links when nothing was saved, got %v", got.Links)
			}
		})
	}
}

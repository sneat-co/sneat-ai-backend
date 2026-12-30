package ports

import "testing"

func TestContact_DisplayName(t *testing.T) {
	tests := []struct {
		contact Contact
		want    string
	}{
		{
			contact: Contact{First: "Alice", Nick: "Ali", Full: "Alice Smith", Title: "Dr. Alice"},
			want:    "Alice",
		},
		{
			contact: Contact{Nick: "Ali", Full: "Alice Smith", Title: "Dr. Alice"},
			want:    "Ali",
		},
		{
			contact: Contact{Full: "Alice Smith", Title: "Dr. Alice"},
			want:    "Alice Smith",
		},
		{
			contact: Contact{Title: "Dr. Alice"},
			want:    "Dr. Alice",
		},
	}

	for _, tt := range tests {
		if got := tt.contact.DisplayName(); got != tt.want {
			t.Errorf("Contact(%+v).DisplayName() = %q, want %q", tt.contact, got, tt.want)
		}
	}
}

func TestErrOccurrenceEditsPaused(t *testing.T) {
	if ErrOccurrenceEditsPaused.Error() == "" {
		t.Fatal("expected non-empty error message")
	}
	if !ErrOccurrenceEditsPaused.Retryable() {
		t.Fatal("expected ErrOccurrenceEditsPaused to be retryable")
	}
}

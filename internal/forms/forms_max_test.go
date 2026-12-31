package forms

import (
	"strings"
	"testing"
	"time"
)

func TestFormsCascadingPhoneStepsAndValidationEdges(t *testing.T) {
	f := Form{
		ID:        "support",
		Title:     "Support Request",
		MultiStep: true,
		Fields: []Field{
			{ID: "email", Type: Email, Label: "Email", Required: true, Step: 1},
			{ID: "phone", Type: Phone, Label: "Phone", Step: 1},
			{ID: "country", Type: Select, Label: "Country", Options: []string{"TR", "DE"}, Step: 2},
			{
				ID:             "city",
				Type:           CascadingSelect,
				Label:          "City",
				DependsOn:      "country",
				Options:        []string{"Istanbul", "Ankara", "Berlin"},
				CascadeOptions: map[string][]string{"TR": {"Istanbul", "Ankara"}, "DE": {"Berlin"}},
				Step:           2,
			},
			{ID: "consent", Type: Checkbox, Label: "Consent", PolicyText: "Accept terms", Step: 2},
		},
		Autoresponder:          true,
		AutoresponderSubject:   "Received",
		AutoresponderBody:      "Thanks.",
		NotificationRecipients: []string{"ops@example.com"},
		ConversionTracking:     true,
		GoogleAdsConversionID:  "AW-123456",
		MetaPixelEventName:     "Lead",
	}
	if err := f.Validate(); err != nil {
		t.Fatalf("valid form failed: %v", err)
	}
	if notice := f.PublicWorkingHoursNotice(time.Now()); notice != "" {
		t.Fatalf("expected empty notice without WorkingHours, got %q", notice)
	}
	if body, err := f.AutoresponderBodyFor(time.Now()); err != nil || body != "Thanks." {
		t.Fatalf("AutoresponderBodyFor = %q err=%v", body, err)
	}
	stable := StableFields(f.Fields)
	if stable[0].ID != "city" {
		t.Fatalf("expected StableFields sorted starting with city, got %s", stable[0].ID)
	}

	// Valid submission
	clean, errs, err := f.NormalizeSubmission(map[string]string{
		"email":   "user@example.com",
		"phone":   "+90 (555) 123-45.67",
		"country": "TR",
		"city":    "Istanbul",
	})
	if err != nil || errs != nil || clean["phone"] != "+90 (555) 123-45.67" {
		t.Fatalf("unexpected normalize valid result: clean=%v errs=%v err=%v", clean, errs, err)
	}

	// Invalid submission values
	_, errs, err = f.NormalizeSubmission(map[string]string{
		"email":   "not-an-email",
		"phone":   "123",
		"country": "TR",
		"city":    "Berlin",
		"extra":   "boom",
		"consent": strings.Repeat("x", MaxValueLength+1),
	})
	if err != nil {
		t.Fatalf("unexpected hard error: %v", err)
	}
	for k, want := range map[string]string{
		"email":   "invalid-email",
		"phone":   "invalid-phone",
		"city":    "invalid-option",
		"extra":   "unknown-field",
		"consent": "value-too-large",
	} {
		if errs[k] != want {
			t.Fatalf("errs[%q] = %q, want %q", k, errs[k], want)
		}
	}

	// Validation failure matrix
	badCases := []Form{
		{ID: "BAD", Title: "X", Fields: f.Fields},
		{ID: "ok", Title: "X"},
		{ID: "ok", Title: "X", Fields: []Field{{ID: "a", Type: Text, Label: "A", Options: []string{"x"}}}},
		{ID: "ok", Title: "X", Fields: []Field{{ID: "a", Type: Select, Label: "A", Options: []string{"x", "x"}}}},
		{ID: "ok", Title: "X", Fields: []Field{{ID: "a", Type: Select, Label: "A", Options: []string{"x"}, DependsOn: "b"}}},
		{ID: "ok", Title: "X", Fields: []Field{{ID: "a", Type: Text, Label: "A", PolicyText: "nope"}}},
		{ID: "ok", Title: "X", Fields: []Field{{ID: "a", Type: "alien", Label: "A"}}},
		{ID: "ok", Title: "X", MultiStep: true, Fields: []Field{{ID: "a", Type: Text, Label: "A", Step: 1}, {ID: "b", Type: Text, Label: "B", Step: 3}}},
		{ID: "ok", Title: "X", Fields: []Field{{ID: "a", Type: CascadingSelect, Label: "A", DependsOn: "missing", Options: []string{"1"}, CascadeOptions: map[string][]string{"p": {"1"}}}}},
		{ID: "ok", Title: "X", Fields: []Field{{ID: "p", Type: Select, Label: "P", Options: []string{"ok"}}, {ID: "a", Type: CascadingSelect, Label: "A", DependsOn: "p", Options: []string{"1"}, CascadeOptions: map[string][]string{"bad": {"1"}}}}},
		{ID: "ok", Title: "X", Autoresponder: true, Fields: []Field{{ID: "a", Type: Text, Label: "A"}}},
		{ID: "ok", Title: "X", Fields: []Field{{ID: "a", Type: Document, Label: "A"}, {ID: "b", Type: Document, Label: "B"}, {ID: "c", Type: Document, Label: "C"}}},
		{ID: "ok", Title: "X", Fields: []Field{{ID: "a", Type: Text, Label: "A"}}, ConversionTracking: false, MetaPixelEventName: "Lead"},
		{ID: "ok", Title: "X", Fields: []Field{{ID: "a", Type: Text, Label: "A"}}, NotificationRecipients: []string{"invalid"}},
		{ID: "ok", Title: "X", Fields: []Field{{ID: "a", Type: Text, Label: "A"}}, AutoresponderSubject: "bad\nline"},
	}
	for i, bad := range badCases {
		if err := bad.Validate(); err == nil {
			t.Fatalf("badCase[%d] unexpectedly validated", i)
		}
	}
	if validPhone("123abc4567") || validPhone("12345") || !validPhone("05551234567") {
		t.Fatal("validPhone edge mismatch")
	}
	if _, _, err := (Form{}).NormalizeSubmission(map[string]string{}); err == nil {
		t.Fatal("expected NormalizeSubmission to fail on invalid form")
	}
}

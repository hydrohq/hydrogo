package site

import (
	"errors"
	"strings"
	"testing"
)

func TestSiteModelValidatorsMax(t *testing.T) {
	if err := ValidateRedirect(Redirect{SourcePath: "/old", TargetPath: "/new", Status: 301}); err != nil {
		t.Fatalf("valid redirect: %v", err)
	}
	for _, bad := range []Redirect{
		{SourcePath: "/same", TargetPath: "/same", Status: 301},
		{SourcePath: "/old", TargetPath: "/new", Status: 302},
		{SourcePath: "/bad\x00path", TargetPath: "/new", Status: 308},
	} {
		if err := ValidateRedirect(bad); !errors.Is(err, ErrInvalidRedirect) {
			t.Fatalf("expected ErrInvalidRedirect for %+v, got %v", bad, err)
		}
	}

	for _, s := range []string{"new", "triaged", "resolved", "deleted"} {
		if err := ValidateInboxStatus(s); err != nil {
			t.Fatalf("ValidateInboxStatus(%q): %v", s, err)
		}
	}
	if err := ValidateInboxStatus("bogus"); !errors.Is(err, ErrInvalidInboxState) {
		t.Fatalf("expected ErrInvalidInboxState, got %v", err)
	}

	for _, st := range []string{"new", "contacted", "qualified", "won", "lost"} {
		if err := ValidateLeadStage(st); err != nil {
			t.Fatalf("ValidateLeadStage(%q): %v", st, err)
		}
	}
	if err := ValidateLeadStage("closed"); !errors.Is(err, ErrInvalidInboxState) {
		t.Fatalf("expected ErrInvalidInboxState stage, got %v", err)
	}

	if err := ValidateLeadAssignee("user-1"); err != nil {
		t.Fatalf("ValidateLeadAssignee valid: %v", err)
	}
	if err := ValidateLeadAssignee("bad\nassignee"); !errors.Is(err, ErrInvalidInboxState) {
		t.Fatalf("expected newline assignee rejected, got %v", err)
	}

	if err := ValidateLeadNote(LeadNote{ID: "n1", SubmissionID: "s1", AuthorID: "u1", Note: "Followed up"}); err != nil {
		t.Fatalf("ValidateLeadNote valid: %v", err)
	}
	if err := ValidateLeadNote(LeadNote{ID: "n1", SubmissionID: "s1", AuthorID: "u1", Note: strings.Repeat("x", 9000)}); !errors.Is(err, ErrInvalidInboxState) {
		t.Fatalf("expected long note rejected, got %v", err)
	}

	if len(SocialPlatforms()) == 0 {
		t.Fatal("expected non-empty SocialPlatforms")
	}
	_ = SocialProfilesFromSettings([]Setting{{Key: "social_instagram", Value: "https://instagram.com/hydrogo"}})
}

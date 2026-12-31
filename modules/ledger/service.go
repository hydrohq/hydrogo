package ledger

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Service orchestrates chart-of-accounts management, atomic double-entry posting,
// immutable reversals, account statements, and daily cash reconciliation.
type Service struct {
	Repository Repository
	Now        func() time.Time
}

func (s Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s Service) CreateAccount(ctx context.Context, in CreateAccountInput) (Account, error) {
	if s.Repository == nil {
		return Account{}, errors.New("ledger repository is required")
	}
	clean, err := ValidateCreateAccount(in)
	if err != nil {
		return Account{}, err
	}
	now := s.now()
	return s.Repository.CreateAccount(ctx, Account{
		ID:         newLedgerID("lacc_"),
		Code:       clean.Code,
		Name:       clean.Name,
		Type:       clean.Type,
		Currency:   clean.Currency,
		EntityType: clean.EntityType,
		EntityID:   clean.EntityID,
		Active:     true,
		CreatedAt:  now,
		UpdatedAt:  now,
	})
}

func (s Service) ListAccounts(ctx context.Context) ([]AccountSummary, error) {
	if s.Repository == nil {
		return nil, errors.New("ledger repository is required")
	}
	return s.Repository.ListAccounts(ctx)
}

func (s Service) GetAccount(ctx context.Context, id string) (Account, error) {
	if s.Repository == nil {
		return Account{}, errors.New("ledger repository is required")
	}
	return s.Repository.GetAccount(ctx, strings.TrimSpace(id))
}

func (s Service) PostJournal(ctx context.Context, in PostJournalInput) (Journal, bool, error) {
	if s.Repository == nil {
		return Journal{}, false, errors.New("ledger repository is required")
	}
	clean, err := ValidatePostJournal(in)
	if err != nil {
		return Journal{}, false, err
	}
	fingerprint := ComputeJournalFingerprint(clean)
	if clean.PostedAt.IsZero() {
		clean.PostedAt = s.now()
	} else {
		clean.PostedAt = clean.PostedAt.UTC()
	}
	return s.Repository.PostJournal(ctx, clean, fingerprint)
}

func (s Service) GetJournal(ctx context.Context, id string) (Journal, error) {
	if s.Repository == nil {
		return Journal{}, errors.New("ledger repository is required")
	}
	return s.Repository.GetJournal(ctx, strings.TrimSpace(id))
}

func (s Service) ReverseJournal(ctx context.Context, journalID, actorID, reason string) (Journal, error) {
	if s.Repository == nil {
		return Journal{}, errors.New("ledger repository is required")
	}
	trimmedReason := strings.TrimSpace(reason)
	if trimmedReason == "" {
		return Journal{}, ErrMemoRequired
	}
	return s.Repository.ReverseJournal(ctx, strings.TrimSpace(journalID), strings.TrimSpace(actorID), trimmedReason, s.now())
}

func (s Service) GetBalance(ctx context.Context, accountID string) (AccountBalance, error) {
	if s.Repository == nil {
		return AccountBalance{}, errors.New("ledger repository is required")
	}
	return s.Repository.GetBalance(ctx, strings.TrimSpace(accountID))
}

func (s Service) GetStatement(ctx context.Context, q StatementQuery) (StatementPage, error) {
	if s.Repository == nil {
		return StatementPage{}, errors.New("ledger repository is required")
	}
	q.AccountID = strings.TrimSpace(q.AccountID)
	if q.Limit <= 0 || q.Limit > 200 {
		q.Limit = 50
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	return s.Repository.GetStatement(ctx, q)
}

func (s Service) ReconcileDay(ctx context.Context, accountID, dateStr string) (DailyReconciliation, error) {
	if s.Repository == nil {
		return DailyReconciliation{}, errors.New("ledger repository is required")
	}
	day := s.now().Truncate(24 * time.Hour)
	if strings.TrimSpace(dateStr) != "" {
		parsed, err := time.Parse("2006-01-02", strings.TrimSpace(dateStr))
		if err != nil {
			return DailyReconciliation{}, errors.New("ledger: date must be YYYY-MM-DD")
		}
		day = parsed.UTC()
	}
	return s.Repository.ReconcileDay(ctx, strings.TrimSpace(accountID), day)
}

func newLedgerID(prefix string) string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%s%d", prefix, time.Now().UnixNano())
	}
	return prefix + hex.EncodeToString(b)
}

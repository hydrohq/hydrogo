package collections

import "context"

// RelationRepointer is optionally implemented by storage backends that track
// incoming foreign-key-safe relation links so duplicate record merges can
// atomically rewire child/referencing records to a surviving primary record.
type RelationRepointer interface {
	RepointIncomingRelations(ctx context.Context, targetCollectionID, fromID, toID string) (int, error)
}

// MergeResult summarizes a transactional record merge operation.
type MergeResult struct {
	Primary        Record   `json:"primary"`
	MergedIDs      []string `json:"merged_ids"`
	RepointedCount int      `json:"repointed_count"`
}

// RepointIncomingRelations rewires all incoming single and many relations
// pointing at fromID in targetCollectionID to point at toID inside the current
// transaction/service.
func (s Service) RepointIncomingRelations(ctx context.Context, targetCollectionID, fromID, toID string) (int, error) {
	if s.Repository == nil {
		return 0, ErrCollectionNotFound
	}
	repointer, ok := s.Repository.(RelationRepointer)
	if !ok {
		return 0, ErrNoTransactions
	}
	return repointer.RepointIncomingRelations(ctx, targetCollectionID, fromID, toID)
}

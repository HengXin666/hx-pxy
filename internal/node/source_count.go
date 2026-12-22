package node

import "context"

// SourceCount is one subscription's share of the inventory by lifecycle state.
type SourceCount struct {
	SourceID string         `json:"source_id"`
	Total    int            `json:"total"`
	States   map[string]int `json:"states"`
}

// CountBySource reports each subscription's node count by lifecycle state.
func (s *Service) CountBySource(ctx context.Context) ([]SourceCount, error) {
	records, err := s.repository.CountNodesBySource(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]SourceCount, 0, len(records))
	for _, record := range records {
		out = append(out, SourceCount{SourceID: record.SourceID, Total: record.Total, States: record.States})
	}
	return out, nil
}

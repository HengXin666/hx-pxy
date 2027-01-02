package proxygroup

import "context"

/*
死节点报告要知道哪些组在 node_ids 里点名了节点
.agents/notes/implemented/feature/2027-01-02-node-dead-cleanup.md
*/
func (s *Service) NodeReferences(ctx context.Context) (map[string][]string, error) {
	records, err := s.repository.ListProxyGroups(ctx)
	if err != nil {
		return nil, err
	}
	references := map[string][]string{}
	for _, record := range records {
		group := fromRecord(record)
		for _, nodeID := range group.SourceSpec.NodeIDs {
			references[nodeID] = append(references[nodeID], group.ID)
		}
	}
	return references, nil
}

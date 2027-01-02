package residential

import (
	"context"
	"errors"
	"fmt"
)

// ErrNoPerNodeDelete: the node's provider has no delete for one session.
var ErrNoPerNodeDelete = errors.New("residential provider has no per-node delete")

/*
死节点清理的源头删除: 住宅节点的来源与 HX-CF-WsPxy 会话销毁
.agents/notes/implemented/feature/2027-01-02-node-dead-cleanup.md
*/
func (s *Service) CleanupSource(ctx context.Context, channelID string) (rotationMode, providerID string, err error) {
	channel, err := s.repository.GetResidentialChannel(ctx, channelID)
	if err != nil {
		return "", "", mapStoreError(err)
	}
	provider, err := s.repository.GetResidentialProvider(ctx, channel.ProviderID)
	if err != nil {
		return "", "", mapStoreError(err)
	}
	return provider.RotationMode, provider.ID, nil
}

// DestroyNodeSession destroys the HX-CF-WsPxy session behind one pooled node
// through the provider's control API. It reads the node row, so it runs
// before the node is deleted, and it writes nothing: the next pool refresh
// replaces the session.
func (s *Service) DestroyNodeSession(ctx context.Context, channelID, fingerprint string) (string, error) {
	channel, err := s.repository.GetResidentialChannel(ctx, channelID)
	if err != nil {
		return "", mapStoreError(err)
	}
	record, err := s.repository.GetResidentialProvider(ctx, channel.ProviderID)
	if err != nil {
		return "", mapStoreError(err)
	}
	if record.RotationMode != RotationHXCFWsPxy {
		return "", ErrNoPerNodeDelete
	}
	sessionID, err := s.wsPxySessionIDFromFingerprint(ctx, channelID, fingerprint)
	if err != nil {
		return "", err
	}
	if sessionID == "" {
		return "", fmt.Errorf("%w: the node carries no hx-cf-wspxy session", ErrInvalid)
	}
	if err := s.wsPxyControl().Destroy(ctx, s.providerFromRecord(record).APIURL, sessionID); err != nil {
		return "", err
	}
	return "hx-cf-wspxy session destroyed", nil
}

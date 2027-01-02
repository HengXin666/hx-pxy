package clientprofile

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/HengXin666/hx-pxy/internal/ipaudit"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// The owner's optional IP audit keys are sealed at rest and never read back
// through the API; GET answers only which ones are set

// IPAuditKeysUpdate is PUT /ip-audit/keys: a non-empty field sets that key,
// Clear names keys to remove, everything else stays
type IPAuditKeysUpdate struct {
	ipaudit.Keys
	Clear []string `json:"clear,omitempty"`
}

func (s *Service) ipAuditKeys(ctx context.Context) (ipaudit.Keys, error) {
	raw, err := s.repository.GetMetadata(ctx, ipAuditKeysMetadataKey)
	if errors.Is(err, store.ErrNotFound) || (err == nil && raw == "") {
		return ipaudit.Keys{}, nil
	}
	if err != nil {
		return ipaudit.Keys{}, err
	}
	sealed, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return ipaudit.Keys{}, fmt.Errorf("decode ip audit keys: %w", err)
	}
	plain, err := s.cipher.Open(sealed, []byte(ipAuditKeysAAD))
	if err != nil {
		return ipaudit.Keys{}, fmt.Errorf("open ip audit keys: %w", err)
	}
	var keys ipaudit.Keys
	if err := json.Unmarshal(plain, &keys); err != nil {
		return ipaudit.Keys{}, fmt.Errorf("decode ip audit keys: %w", err)
	}
	return keys, nil
}

// IPAuditKeys reports which keys are set
func (s *Service) IPAuditKeys(ctx context.Context) (IPAuditKeyState, error) {
	keys, err := s.ipAuditKeys(ctx)
	if err != nil {
		return nil, err
	}
	return keyState(keys), nil
}

// SetIPAuditKeys applies an update and reports which keys are set
func (s *Service) SetIPAuditKeys(ctx context.Context, update IPAuditKeysUpdate) (IPAuditKeyState, error) {
	keys, err := s.ipAuditKeys(ctx)
	if err != nil {
		return nil, err
	}
	fields := keyFields(&keys)
	for name, value := range keyFields(&update.Keys) {
		if trimmed := strings.TrimSpace(*value); trimmed != "" {
			*fields[name] = trimmed
		}
	}
	for _, name := range update.Clear {
		field, ok := fields[name]
		if !ok {
			return nil, fmt.Errorf("%w: unknown key %q", ErrInvalid, name)
		}
		*field = ""
	}
	plain, err := json.Marshal(keys)
	if err != nil {
		return nil, err
	}
	sealed, err := s.cipher.Seal(plain, []byte(ipAuditKeysAAD))
	if err != nil {
		return nil, fmt.Errorf("seal ip audit keys: %w", err)
	}
	if err := s.repository.SetMetadata(ctx, ipAuditKeysMetadataKey, base64.StdEncoding.EncodeToString(sealed)); err != nil {
		return nil, err
	}
	return keyState(keys), nil
}

// keyFields names every key by its JSON name
func keyFields(keys *ipaudit.Keys) map[string]*string {
	return map[string]*string{
		"ipinfo": &keys.IPInfo, "ip2location": &keys.IP2Location, "proxycheck": &keys.ProxyCheck,
		"abuseipdb": &keys.AbuseIPDB, "scamalyticsUser": &keys.ScamalyticsUser, "scamalytics": &keys.Scamalytics,
		"cloudflare": &keys.Cloudflare, "ipqualityscore": &keys.IPQualityScore, "ipdata": &keys.IPData,
	}
}

func keyState(keys ipaudit.Keys) IPAuditKeyState {
	state := IPAuditKeyState{}
	for name, value := range keyFields(&keys) {
		state[name] = *value != ""
	}
	return state
}

package remote

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/HengXin666/hx-pxy/internal/store"
)

// Repository is the store surface of the remote registry.
type Repository interface {
	ListRemotes(context.Context) ([]store.RemoteRecord, error)
	GetRemote(context.Context, string) (store.RemoteRecord, error)
	CreateRemote(context.Context, store.RemoteRecord) error
	UpdateRemote(context.Context, store.RemoteRecord) error
	DeleteRemote(context.Context, string) error
}

// Cipher seals API keys at rest with the daemon's master key.
type Cipher interface {
	Seal([]byte, []byte) ([]byte, error)
	Open([]byte, []byte) ([]byte, error)
}

// Endpoint is where one request to a remote goes. APIKey is the plain key;
// it lives only in memory for the request and is never logged.
type Endpoint struct {
	Base   *url.URL
	APIKey string
}

// Service is the remote registry and connection resolver.
type Service struct {
	repository Repository
	cipher     Cipher
	logger     *slog.Logger
	now        func() time.Time
	transport  *http.Transport
	tunnels    *tunnelManager

	mu        sync.Mutex
	lastTests map[string]TestResult
}

type Option func(*Service)

// WithSSHCommand replaces the ssh executable (tests use a fake).
func WithSSHCommand(command string) Option {
	return func(s *Service) { s.tunnels.command = command }
}

// WithIdleTimeout changes how long an unused tunnel stays open.
func WithIdleTimeout(idle time.Duration) Option { return func(s *Service) { s.tunnels.idle = idle } }

// WithTLSConfig sets the TLS client configuration (tests trust their own CA).
func WithTLSConfig(config *tls.Config) Option {
	return func(s *Service) { s.transport.TLSClientConfig = config }
}

func WithClock(now func() time.Time) Option { return func(s *Service) { s.now = now } }

/*
远程服务器: 本机守护进程登记远程 hx-pxyd 并透传管理 API
.agents/notes/implemented/feature/2026-12-20-remote-servers.md
*/
func NewService(repository Repository, cipher Cipher, logger *slog.Logger, options ...Option) (*Service, error) {
	if repository == nil || cipher == nil {
		return nil, errors.New("remote repository and cipher are required")
	}
	if logger == nil {
		logger = slog.Default()
	}
	service := &Service{
		repository: repository,
		cipher:     cipher,
		logger:     logger,
		now:        time.Now,
		transport: &http.Transport{
			DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
			MaxIdleConnsPerHost:   4,
			IdleConnTimeout:       90 * time.Second,
			ForceAttemptHTTP2:     true,
		},
		tunnels:   newTunnelManager("ssh", IdleTimeout, logger),
		lastTests: make(map[string]TestResult),
	}
	for _, option := range options {
		option(service)
	}
	return service, nil
}

// Transport is the round tripper every request to a remote uses.
func (s *Service) Transport() http.RoundTripper { return s.transport }

// Close stops every ssh tunnel; the daemon defers it.
func (s *Service) Close() {
	s.tunnels.closeAll()
	s.transport.CloseIdleConnections()
}

func (s *Service) List(ctx context.Context) ([]Remote, error) {
	records, err := s.repository.ListRemotes(ctx)
	if err != nil {
		return nil, err
	}
	remotes := make([]Remote, 0, len(records))
	for _, record := range records {
		view, err := s.view(record)
		if err != nil {
			return nil, err
		}
		remotes = append(remotes, view)
	}
	return remotes, nil
}

func (s *Service) Get(ctx context.Context, id string) (Remote, error) {
	record, err := s.record(ctx, id)
	if err != nil {
		return Remote{}, err
	}
	return s.view(record)
}

func (s *Service) Create(ctx context.Context, input Input) (Remote, error) {
	input, err := input.normalize()
	if err != nil {
		return Remote{}, err
	}
	id, err := newID()
	if err != nil {
		return Remote{}, err
	}
	now := s.now().UTC()
	record := store.RemoteRecord{ID: id, CreatedAt: now, UpdatedAt: now}
	if err := s.fill(&record, input); err != nil {
		return Remote{}, err
	}
	if err := s.repository.CreateRemote(ctx, record); err != nil {
		return Remote{}, mapStoreError(err)
	}
	s.logger.Info("remote registered", "remote_id", id, "transport", record.Transport)
	return s.view(record)
}

// Update replaces a remote. Its tunnel and last test belong to the old
// target, so both are dropped.
func (s *Service) Update(ctx context.Context, id string, input Input) (Remote, error) {
	input, err := input.normalize()
	if err != nil {
		return Remote{}, err
	}
	record, err := s.record(ctx, id)
	if err != nil {
		return Remote{}, err
	}
	record.UpdatedAt = s.now().UTC()
	if err := s.fill(&record, input); err != nil {
		return Remote{}, err
	}
	if err := s.repository.UpdateRemote(ctx, record); err != nil {
		return Remote{}, mapStoreError(err)
	}
	s.forget(id)
	s.logger.Info("remote updated", "remote_id", id, "transport", record.Transport)
	return s.view(record)
}

func (s *Service) Delete(ctx context.Context, id string) error {
	if err := s.repository.DeleteRemote(ctx, id); err != nil {
		return mapStoreError(err)
	}
	s.forget(id)
	s.logger.Info("remote deleted", "remote_id", id)
	return nil
}

// Dial resolves where a request to the remote goes, starting its ssh tunnel
// when needed. release must be called when the request ends.
func (s *Service) Dial(ctx context.Context, id string) (Endpoint, func(), error) {
	record, err := s.record(ctx, id)
	if err != nil {
		return Endpoint{}, nil, err
	}
	key, err := s.openKey(record)
	if err != nil {
		return Endpoint{}, nil, err
	}
	switch Transport(record.Transport) {
	case TransportSSH:
		var target SSHTarget
		if err := json.Unmarshal([]byte(record.SSHJSON), &target); err != nil {
			return Endpoint{}, nil, fmt.Errorf("decode ssh target: %w", err)
		}
		port, release, err := s.tunnels.acquire(ctx, id, target)
		if err != nil {
			return Endpoint{}, nil, &Failure{Code: CodeUnreachable, Message: err.Error()}
		}
		base := &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(port))}
		return Endpoint{Base: base, APIKey: key}, release, nil
	default:
		base, err := url.Parse(record.URL)
		if err != nil {
			return Endpoint{}, nil, fmt.Errorf("parse remote url: %w", err)
		}
		return Endpoint{Base: base, APIKey: key}, func() {}, nil
	}
}

func (s *Service) record(ctx context.Context, id string) (store.RemoteRecord, error) {
	record, err := s.repository.GetRemote(ctx, id)
	if err != nil {
		return store.RemoteRecord{}, mapStoreError(err)
	}
	return record, nil
}

// fill writes a normalized input into a record, sealing a new key.
func (s *Service) fill(record *store.RemoteRecord, input Input) error {
	record.Name, record.Transport, record.URL, record.SSHJSON = input.Name, string(input.Transport), input.URL, ""
	if input.SSH != nil {
		encoded, err := json.Marshal(input.SSH)
		if err != nil {
			return err
		}
		record.SSHJSON = string(encoded)
	}
	if input.APIKey == nil {
		return nil
	}
	if *input.APIKey == "" {
		record.APIKeySealed = nil
		return nil
	}
	sealed, err := s.cipher.Seal([]byte(*input.APIKey), keyAD(record.ID))
	if err != nil {
		return fmt.Errorf("seal remote api key: %w", err)
	}
	record.APIKeySealed = sealed
	return nil
}

func (s *Service) openKey(record store.RemoteRecord) (string, error) {
	if len(record.APIKeySealed) == 0 {
		return "", nil
	}
	plain, err := s.cipher.Open(record.APIKeySealed, keyAD(record.ID))
	if err != nil {
		return "", fmt.Errorf("open remote api key: %w", err)
	}
	return string(plain), nil
}

func (s *Service) view(record store.RemoteRecord) (Remote, error) {
	key, err := s.openKey(record)
	if err != nil {
		return Remote{}, err
	}
	view := Remote{
		ID: record.ID, Name: record.Name, Transport: Transport(record.Transport), URL: record.URL,
		APIKeyMasked: MaskKey(key), CreatedAt: record.CreatedAt, UpdatedAt: record.UpdatedAt,
	}
	if record.SSHJSON != "" {
		var target SSHTarget
		if err := json.Unmarshal([]byte(record.SSHJSON), &target); err != nil {
			return Remote{}, fmt.Errorf("decode ssh target: %w", err)
		}
		view.SSH = &target
	}
	s.mu.Lock()
	if last, ok := s.lastTests[record.ID]; ok {
		view.LastTest = &last
	}
	s.mu.Unlock()
	return view, nil
}

func (s *Service) forget(id string) {
	s.tunnels.close(id)
	s.mu.Lock()
	delete(s.lastTests, id)
	s.mu.Unlock()
}

// keyAD binds a sealed key to its remote, so a key copied onto another row
// does not open.
func keyAD(id string) []byte { return []byte("remote-api-key:" + id) }

func mapStoreError(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return ErrNotFound
	case errors.Is(err, store.ErrConflict):
		return ErrConflict
	default:
		return err
	}
}

func newID() (string, error) {
	var buffer [12]byte
	if _, err := rand.Read(buffer[:]); err != nil {
		return "", fmt.Errorf("generate remote id: %w", err)
	}
	return "remote-" + hex.EncodeToString(buffer[:]), nil
}

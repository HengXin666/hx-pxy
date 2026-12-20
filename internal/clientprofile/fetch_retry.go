package clientprofile

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/HengXin666/hx-pxy/internal/subscription"
)

// ProxyFetcher is a Fetcher that can also download through the loopback
// fetch listener (FetchGroup), the second try after a direct failure.
type ProxyFetcher interface {
	FetchVia(ctx context.Context, url, proxyAddress string) (Fetched, error)
}

// remoteViaLoader is the subscription loader's proxied entry point.
type remoteViaLoader interface {
	LoadRemoteVia(context.Context, subscription.SourceConfig, subscription.FetchCondition, string) (subscription.FetchResult, error)
}

func (f SubscriptionFetcher) FetchVia(ctx context.Context, url, proxyAddress string) (Fetched, error) {
	loader, ok := f.Loader.(remoteViaLoader)
	if !ok {
		return Fetched{}, errors.New("the subscription loader cannot use a proxy")
	}
	result, err := loader.LoadRemoteVia(ctx, subscription.SourceConfig{
		URL: url, UserAgent: vergeUserAgent, TimeoutSeconds: 30,
	}, subscription.FetchCondition{}, proxyAddress)
	if err != nil {
		return Fetched{}, err
	}
	return Fetched{Content: result.Content, Usage: ParseUserInfo(result.Metadata.UserInfo)}, nil
}

/*
客户端 profile 下载直连失败后经 hx-fastest 抓取监听重试, 自动更新失败按 1, 5, 15 分钟退避 (#51 R16)
.agents/notes/implemented/bug-fix/2026-12-20-client-profile-fetch-fallback.md
*/
func (s *Service) fetchViaProxy(ctx context.Context, url string, direct error) (Fetched, error) {
	via, ok := s.fetcher.(ProxyFetcher)
	if !ok || ctx.Err() != nil {
		return Fetched{}, direct
	}
	// Without an active profile there is no subscription node behind the
	// fetch group, so the listener would have nowhere to send the request.
	settings, err := s.Settings(ctx)
	if err != nil || settings.ActiveProfile == "" {
		return Fetched{}, direct
	}
	proxy, err := s.FetchProxy(ctx)
	if err != nil {
		return Fetched{}, fmt.Errorf("direct: %w; %s unavailable: %v", direct, FetchGroup, err)
	}
	fetched, err := via.FetchVia(ctx, url, proxy.Address)
	if err != nil {
		return Fetched{}, fmt.Errorf("direct: %w; via %s: %v", direct, FetchGroup, err)
	}
	s.logger.Info("client profile downloaded through the fetch group after a direct failure",
		"component", "clientprofile", "group", FetchGroup, "direct_error", direct.Error())
	return fetched, nil
}

// autoUpdateBackoff is the wait after the first, second and third failed
// automatic refresh in a row; later failures wait the profile's interval.
var autoUpdateBackoff = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute}

// retryDelay is how long after a failed attempt the next one is due.
func retryDelay(failures int, interval time.Duration) time.Duration {
	if failures < 1 || failures > len(autoUpdateBackoff) {
		return interval
	}
	return min(autoUpdateBackoff[failures-1], interval)
}

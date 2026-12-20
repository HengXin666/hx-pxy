package subscription

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
)

/*
客户端 profile 下载直连失败后经 hx-fastest 抓取监听重试, 自动更新失败按 1, 5, 15 分钟退避 (#51 R16)
.agents/notes/implemented/bug-fix/2026-12-20-client-profile-fetch-fallback.md
*/
func (loader *DefaultSourceLoader) LoadRemoteVia(
	ctx context.Context,
	config SourceConfig,
	condition FetchCondition,
	proxyAddress string,
) (FetchResult, error) {
	proxy, err := loopbackProxyURL(proxyAddress)
	if err != nil {
		return FetchResult{}, err
	}
	return loader.loadRemote(ctx, config, condition, proxy)
}

// loopbackProxyURL accepts only an HTTP proxy on a loopback literal: the
// data plane's own fetch listener, never a proxy a caller names freely.
func loopbackProxyURL(address string) (*url.URL, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || port == "" {
		return nil, fmt.Errorf("fetch proxy address %q is not host:port", address)
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return nil, errors.New("fetch proxy must be a loopback address")
	}
	return &url.URL{Scheme: "http", Host: net.JoinHostPort(host, port)}, nil
}

func proxyFunc(proxy *url.URL) func(*http.Request) (*url.URL, error) {
	if proxy == nil {
		return nil
	}
	return http.ProxyURL(proxy)
}

// validateProxiedTarget is the private-address guard for a load whose DNS
// happens in the proxy: a literal restricted address or localhost is still
// refused here, a name is resolved by the remote node, not on this host.
func validateProxiedTarget(target *url.URL, allowPrivate bool) error {
	if allowPrivate {
		return nil
	}
	host := target.Hostname()
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".localhost") {
		return errors.New("subscription host is restricted")
	}
	if ip := net.ParseIP(host); ip != nil && isRestrictedAddress(ip) {
		return fmt.Errorf("subscription host resolved to restricted address %s", ip)
	}
	return nil
}

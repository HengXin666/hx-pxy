package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// The fake internet answers every source of the audit from the recorded
// aws-oregon exit (internal/ipaudit/testdata), rewritten for the exit that
// asks; the exit is the loopback source address its SOCKS5 server dialed
// from. A few exit profiles change the answers so every class shows up

const recordedIP = "198.51.100.45"

type answer struct {
	Status   int
	Location string
	Body     string
}

type fakeNet struct {
	recorded map[string]answer
	mu       sync.Mutex
	hits     map[string]int
}

func loadRecording(dir string) (map[string]answer, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "index.json"))
	if err != nil {
		return nil, err
	}
	var index map[string]struct {
		Status   int    `json:"status"`
		Location string `json:"location"`
		Body     string `json:"body"`
	}
	if err := json.Unmarshal(raw, &index); err != nil {
		return nil, err
	}
	recorded := map[string]answer{}
	for url, entry := range index {
		body, err := os.ReadFile(filepath.Join(dir, entry.Body))
		if err != nil {
			return nil, err
		}
		recorded[url] = answer{Status: entry.Status, Location: entry.Location, Body: string(body)}
	}
	return recorded, nil
}

// exitIP maps the loopback source 127.1.a.b to the exit 198.18.a.b
func exitIP(remote string) (string, int) {
	host, _, _ := net.SplitHostPort(remote)
	ip := net.ParseIP(host).To4()
	if ip == nil || ip[0] != 127 || ip[1] != 1 {
		return "", -1
	}
	return fmt.Sprintf("198.18.%d.%d", ip[2], ip[3]), int(ip[2])<<8 | int(ip[3])
}

func reversed(ip string) string {
	parts := strings.Split(ip, ".")
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	return strings.Join(parts, ".")
}

// profile is what kind of exit index is
func profile(index int) string {
	switch index % 10 {
	case 4, 5, 8:
		return "residential"
	case 6:
		return "polluted"
	case 7:
		return "ai-blocked"
	}
	return "datacenter"
}

func (f *fakeNet) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	ip, index := exitIP(request.RemoteAddr)
	if ip == "" {
		http.Error(writer, "unknown exit", http.StatusBadGateway)
		return
	}
	scheme := "https"
	if request.TLS == nil {
		scheme = "http"
	}
	url := scheme + "://" + request.Host + request.URL.RequestURI()
	f.mu.Lock()
	f.hits[request.Host]++
	f.mu.Unlock()
	got := f.lookup(url, ip, index)
	if got.Location != "" {
		writer.Header().Set("Location", got.Location)
	}
	writer.WriteHeader(got.Status)
	_, _ = writer.Write([]byte(got.Body))
}

func (f *fakeNet) lookup(url, ip string, index int) answer {
	kind := profile(index)
	if override, ok := overrides(url, ip, kind); ok {
		return override
	}
	key := strings.ReplaceAll(strings.ReplaceAll(url, reversed(ip), reversed(recordedIP)), ip, recordedIP)
	recorded, ok := f.recorded[key]
	if !ok {
		return answer{Status: http.StatusNotFound, Body: "not recorded"}
	}
	recorded.Body = strings.ReplaceAll(recorded.Body, recordedIP, ip)
	if kind == "residential" && strings.HasPrefix(url, "https://proxycheck.io/") {
		recorded.Body = strings.ReplaceAll(recorded.Body, `"Hosting"`, `"Residential"`)
	}
	recorded.Location = strings.ReplaceAll(recorded.Location, recordedIP, ip)
	return recorded
}

const page = "<html>ok</html>"

func overrides(url, ip, kind string) (answer, bool) {
	clean := kind == "datacenter" || kind == "residential"
	switch {
	case strings.HasPrefix(url, "https://www.netflix.com/title/"):
		if clean {
			return answer{Status: 200, Body: page}, true
		}
		return answer{Status: 404, Body: "Not Found"}, true
	case url == "https://www.youtube.com/premium":
		if clean {
			return answer{Status: 200, Body: `<html>"countryCode":"US"</html>`}, true
		}
		return answer{Status: 200, Body: "Premium is not available in your country"}, true
	case url == "https://www.reddit.com/r/popular/", url == "https://www.instagram.com/instagram/":
		if kind == "polluted" {
			return answer{Status: 403, Body: "blocked by network security"}, true
		}
		return answer{Status: 200, Body: page}, true
	case strings.HasPrefix(url, "https://www.google.com/search") && kind == "polluted":
		return answer{Status: 302, Location: "https://www.google.com/sorry/index"}, true
	case strings.HasPrefix(url, "https://api.greynoise.io/") && kind == "polluted":
		return answer{Status: 200, Body: `{"ip":"` + ip + `","noise":true,"riot":false,"classification":"malicious"}`}, true
	case url == "https://claude.ai/":
		if kind == "ai-blocked" {
			return answer{Status: 302, Location: "https://claude.ai/app-unavailable-in-region"}, true
		}
		return answer{Status: 200, Body: page}, true
	case url == "https://ios.chat.openai.com/" && kind != "ai-blocked":
		return answer{Status: 200, Body: page}, true
	case url == "https://api.openai.com/v1/models" && kind == "ai-blocked":
		return answer{Status: 403, Body: `{"error":{"code":"unsupported_country_region_territory","message":"unsupported_country"}}`}, true
	case strings.HasPrefix(url, "https://api.ipapi.is/"):
		return ipapiIs(ip, kind), true
	case strings.HasPrefix(url, "http://ip-api.com/json/") && kind == "residential":
		return answer{Status: 200, Body: `{"status":"success","countryCode":"US","as":"AS7922 Comcast Cable","mobile":false,"proxy":false,"hosting":false,"query":"` + ip + `"}`}, true
	case strings.HasPrefix(url, "https://api.layer3intel.com/") && kind == "residential":
		return answer{Status: 200, Body: `{"ip":"` + ip + `","type":"residential","flags":{"hosting":false,"proxy":false,"vpn":false,"tor":false}}`}, true
	}
	return answer{}, false
}

func ipapiIs(ip, kind string) answer {
	asnType, companyType, datacenter := "hosting", "hosting", true
	if kind == "residential" {
		asnType, companyType, datacenter = "isp", "isp", false
	}
	body, _ := json.Marshal(map[string]any{
		"ip": ip, "is_datacenter": datacenter, "is_abuser": kind == "polluted",
		"asn":      map[string]any{"asn": 64500, "org": "Example Net", "type": asnType},
		"company":  map[string]any{"type": companyType, "name": "Example Net"},
		"location": map[string]any{"country_code": "US"},
	})
	return answer{Status: 200, Body: string(body)}
}

// authority signs a certificate for whatever name the client asks
type authority struct {
	cert  *x509.Certificate
	key   *ecdsa.PrivateKey
	mu    sync.Mutex
	cache map[string]*tls.Certificate
}

func newAuthority(pemPath string) (*authority, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "ipaudit-e2e CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(48 * time.Hour), IsCA: true,
		KeyUsage: x509.KeyUsageCertSign, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	cert, _ := x509.ParseCertificate(der)
	if err := os.WriteFile(pemPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		return nil, err
	}
	return &authority{cert: cert, key: key, cache: map[string]*tls.Certificate{}}, nil
}

func (a *authority) certificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	name := hello.ServerName
	a.mu.Lock()
	defer a.mu.Unlock()
	if cached, ok := a.cache[name]; ok {
		return cached, nil
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(47 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	if name == "" {
		template.IPAddresses = []net.IP{net.ParseIP("1.1.1.1")}
	} else {
		template.DNSNames = []string{name}
	}
	der, err := x509.CreateCertificate(rand.Reader, template, a.cert, &key.PublicKey, a.key)
	if err != nil {
		return nil, err
	}
	issued := &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	a.cache[name] = issued
	return issued, nil
}

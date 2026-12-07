package capture

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"github.com/google/uuid"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Short-lived, uniquely named test CA. No existing project/OS/device trust or
// certificate is modified. Only the public DER is served to the declared phone.
func phoneAcceptanceCA(t *testing.T, r *Runtime, s Session, label string) ([]byte, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		t.Fatal(err)
	}
	name := "TestCenter iOS Test " + label
	template := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: name, Organization: []string{"TestCenter Synthetic Acceptance"}}, NotBefore: time.Now().Add(-5 * time.Minute), NotAfter: time.Now().Add(24 * time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	encodedKey, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	combined := append(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: encodedKey}), cert...)
	dir := filepath.Join(r.PrivateRoot(), "ca", fmt.Sprintf("%x", shaOwner(s.OwnerID)))
	if err = privateDir(dir); err != nil {
		t.Fatal(err)
	}
	for filename, data := range map[string][]byte{"mitmproxy-ca.pem": combined, "mitmproxy-ca-cert.pem": cert} {
		if err = os.WriteFile(filepath.Join(dir, filename), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return der, name
}
func phoneAcceptanceCertServer(t *testing.T, deviceIP, host, nonce string, der []byte) string {
	t.Helper()
	listener, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, MaxHeaderBytes: 8192, Handler: phoneAcceptanceCertHandler(deviceIP, nonce, der)}
	go server.Serve(listener)
	t.Cleanup(func() { server.Close() })
	return "http://" + net.JoinHostPort(host, strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)) + "/capture-phone-ca/" + nonce + ".cer"
}
func phoneAcceptanceCertHandler(deviceIP, nonce string, der []byte) http.Handler {
	path := "/capture-phone-ca/" + nonce + ".cer"
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		peer, _, err := net.SplitHostPort(req.RemoteAddr)
		ip := net.ParseIP(peer)
		if err != nil || ip == nil || (!ip.IsLoopback() && peer != deviceIP) || req.Method != "GET" || req.URL.Path != path || req.URL.RawQuery != "" {
			w.WriteHeader(404)
			return
		}
		w.Header().Set("Content-Type", "application/x-x509-ca-cert")
		w.Header().Set("Content-Disposition", `attachment; filename="TestCenter-iOS-Test-`+nonce[:8]+`.cer"`)
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Write(der)
	})
}

// Explicit manual iOS acceptance fixture, not a platform endpoint. It never
// installs apps/profiles or changes the system proxy. HTTPS mode requires the
// user to manually trust only its short-lived test certificate. Every
// HTTP request is answered locally by a synthetic mock before any upstream
// connection. Only the declared private device IP and loopback are admitted.
func TestPhoneHTTPAcceptanceHelper(t *testing.T) {
	deviceIP := os.Getenv("TESTCENTER_CAPTURE_PHONE_HTTP_IP")
	if deviceIP == "" {
		t.Skip("explicit manual real-device HTTP fixture only")
	}
	ip := net.ParseIP(deviceIP)
	host := os.Getenv("TESTCENTER_CAPTURE_PHONE_HTTP_HOST")
	if ip == nil || !ip.IsPrivate() || ip.IsLoopback() || !regexp.MustCompile(`^[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?\.local$`).MatchString(host) {
		t.Fatal("explicit private device and existing Bonjour hostname required")
	}
	store, root := integrationStore(t)
	s := syntheticSession(t, store, Automated)
	if _, err := store.DB.ExecContext(context.Background(), "UPDATE capture_sessions SET listen_host=? WHERE id=? AND owner_id=?", deviceIP, s.ID, s.OwnerID); err != nil {
		t.Fatal(err)
	}
	s.ListenHost = deviceIP
	tlsMode := os.Getenv("TESTCENTER_CAPTURE_PHONE_HTTPS") == "1"
	scheme, stage := "http", "HTTP"
	if tlsMode {
		scheme, stage = "https", "HTTPS"
	}
	nonce := strings.ReplaceAll(uuid.NewString(), "-", "")
	path := "/capture-phone-probe/" + nonce
	payload, _ := json.Marshal(map[string]any{"test": "TestCenter synthetic " + stage + " acceptance", "status": "ok", "nonce": nonce, "personal_content": false})
	rule := debugRule("mock", "request", "~http", string(payload))
	rule.Status = 200
	doc := EmptyRules()
	doc.Rules = []Rule{rule}
	var publicCA []byte
	var caName string
	engine := fixtureRuntime(t, store, root, s, doc, func(r *Runtime) {
		if tlsMode {
			publicCA, caName = phoneAcceptanceCA(t, r, s, nonce[:8])
		}
	})
	current, err := store.Session(context.Background(), s.ID, s.OwnerID)
	if err != nil {
		t.Fatal(err)
	}
	// Verify origin-form browsing (no phone proxy setting) against this exact
	// pinned engine. A self-test is never treated as phone evidence.
	checkURL := "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(current.ProxyPort)) + path
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: nil}}
	t.Cleanup(client.CloseIdleConnections)
	if tlsMode {
		pool := x509.NewCertPool()
		cert, err := x509.ParseCertificate(publicCA)
		if err != nil {
			t.Fatal(err)
		}
		pool.AddCert(cert)
		dial := func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort("127.0.0.1", strconv.Itoa(current.ProxyPort)))
		}
		checkURL = "https://" + net.JoinHostPort(host, strconv.Itoa(current.ProxyPort)) + path
		rejected := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: nil, DialContext: dial, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: x509.NewCertPool(), ServerName: host}}}
		t.Cleanup(rejected.CloseIdleConnections)
		if reply, err := rejected.Get(checkURL); err == nil {
			reply.Body.Close()
			t.Fatal("untrusted test CA was accepted")
		}
		client.Transport = &http.Transport{Proxy: nil, DialContext: dial, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool, ServerName: host}}
	}
	response, err := client.Get(checkURL)
	if err != nil {
		t.Fatal("local ingress check failed", err)
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, 4096))
	response.Body.Close()
	if err != nil || response.StatusCode != 200 || string(raw) != string(payload) {
		t.Fatal("origin-form HTTP is not supported by this fixture", response.StatusCode, err)
	}
	if tlsMode {
		url := phoneAcceptanceCertServer(t, deviceIP, host, nonce, publicCA)
		fingerprint := sha256.Sum256(publicCA)
		fmt.Printf("PHONE_CA_DOWNLOAD_URL=%s\nPHONE_CA_NAME=%s\nPHONE_CA_SHA256=%s\n", url, caName, hex.EncodeToString(fingerprint[:]))
	}
	fmt.Printf("PHONE_%s_READY_URL=%s://%s%s\n", stage, scheme, net.JoinHostPort(host, strconv.Itoa(current.ProxyPort)), path)
	fmt.Println("PHONE_ACCEPTANCE_SCOPE=single declared device; synthetic local response; no system proxy changes; HTTPS requires explicit manual test-CA trust; expires after 10 minutes")
	peerPattern := regexp.MustCompile(`^\('` + regexp.QuoteMeta(deviceIP) + `', [0-9]+\)$`)
	deadline := time.Now().Add(10 * time.Minute)
	for time.Now().Before(deadline) {
		page, err := store.Flows(context.Background(), s.ID, "http", nonce, 1)
		if err != nil {
			t.Fatal(err)
		}
		for _, summary := range page.Items {
			var flow FlowSummary
			if json.Unmarshal(summary, &flow) != nil || flow.ResponseStatus == nil || *flow.ResponseStatus != 200 {
				continue
			}
			raw, err := store.Detail(context.Background(), s.ID, flow.ID)
			if err != nil {
				t.Fatal(err)
			}
			var detail struct {
				Client  string   `json:"client"`
				Headers []Header `json:"request_headers"`
				Body    BodyRef  `json:"response_body"`
			}
			if json.Unmarshal(raw, &detail) != nil || !peerPattern.MatchString(detail.Client) {
				continue
			}
			iphone := false
			for _, header := range detail.Headers {
				if strings.EqualFold(header.Name, "User-Agent") && strings.Contains(header.Value, "iPhone") {
					iphone = true
				}
			}
			if !iphone {
				continue
			}
			if tlsMode {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				inspection, err := engine.Inspect(ctx, s, flow.ID)
				cancel()
				if err != nil {
					t.Fatal(err)
				}
				var info struct {
					Flow struct {
						Client struct {
							TLS bool   `json:"tls"`
							SNI string `json:"sni"`
						}
					}
				}
				if json.Unmarshal(inspection, &info) != nil || !info.Flow.Client.TLS || !strings.EqualFold(info.Flow.Client.SNI, host) {
					t.Fatal("phone TLS/SNI not verified")
				}
			}
			preview, err := engine.ReadBodyPreview(context.Background(), s, detail.Body)
			if err != nil || preview.Text != string(payload) {
				t.Fatal("phone response bytes are not verified", err)
			}
			if err = engine.Stop(s.ID); err != nil {
				t.Fatal(err)
			}
			final := waitStopped(t, engine, s, 25*time.Second)
			if final.State != "stopped" || final.Warning != "" {
				t.Fatal("phone fixture ended incompletely", final.State, final.Warning)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			archive, err := engine.VerifyArchive(ctx, s, "native.mitm")
			cancel()
			if err != nil || archive.Health != "complete" || archive.Records < 2 {
				t.Fatal("phone native archive incomplete", err)
			}
			fmt.Printf("PHONE_%s_PASS=declared peer + iPhone browser + fresh probe + status200 + full body SHA verified; tls_checked=%t; archive_records=%d; health=complete\n", stage, tlsMode, archive.Records)
			return
		}
		time.Sleep(time.Second)
	}
	t.Fatal("phone probe timed out; no real-device pass claimed")
}

func TestPhoneAcceptanceCertificateGuards(t *testing.T) {
	const device, nonce = "192.0.2.10", "0123456789abcdef0123456789abcdef"
	der := []byte("synthetic public certificate bytes")
	handler := phoneAcceptanceCertHandler(device, nonce, der)
	path := "/capture-phone-ca/" + nonce + ".cer"
	tests := []struct {
		name, peer, method, path string
		status                   int
	}{
		{"declared device", device + ":1234", "GET", path, 200},
		{"loopback self-check", "127.0.0.1:1234", "GET", path, 200},
		{"other device", "192.0.2.11:1234", "GET", path, 404},
		{"forged forwarded header", "192.0.2.11:1234", "GET", path, 404},
		{"post refused", device + ":1234", "POST", path, 404},
		{"private key refused", device + ":1234", "GET", "/mitmproxy-ca.pem", 404},
		{"query refused", device + ":1234", "GET", path + "?download=1", 404},
		{"malformed peer", "invalid", "GET", path, 404},
		{"unparseable IP", "invalid:1234", "GET", path, 404},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			req := httptest.NewRequest(test.method, test.path, nil)
			req.RemoteAddr = test.peer
			req.Header.Set("X-Forwarded-For", device)
			reply := httptest.NewRecorder()
			handler.ServeHTTP(reply, req)
			if reply.Code != test.status {
				t.Fatalf("status %d", reply.Code)
			}
			if test.status == 200 {
				if reply.Body.String() != string(der) || reply.Header().Get("Cache-Control") != "no-store" || reply.Header().Get("Content-Type") != "application/x-x509-ca-cert" {
					t.Fatal("public bytes/headers differ")
				}
			} else if reply.Body.Len() != 0 {
				t.Fatal("rejected request leaked data")
			}
		})
	}
	t.Run("parallel immutable public response", func(t *testing.T) {
		var group sync.WaitGroup
		for range 16 {
			group.Add(1)
			go func() {
				defer group.Done()
				req := httptest.NewRequest("GET", path, nil)
				req.RemoteAddr = device + ":1234"
				reply := httptest.NewRecorder()
				handler.ServeHTTP(reply, req)
				if reply.Code != 200 || reply.Body.String() != string(der) {
					t.Error("concurrent public bytes differ")
				}
			}()
		}
		group.Wait()
	})
}

func TestPhoneAcceptanceEphemeralCA(t *testing.T) {
	r := NewRuntime(t.TempDir(), Store{})
	r.DataRoot = t.TempDir()
	s := Session{OwnerID: "capture-test-synthetic-ca"}
	der, name := phoneAcceptanceCA(t, r, s, "synthetic")
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	if !cert.IsCA || cert.Subject.CommonName != name || cert.NotAfter.Sub(cert.NotBefore) > 25*time.Hour || cert.CheckSignatureFrom(cert) != nil {
		t.Fatal("invalid synthetic CA constraints")
	}
	dir := filepath.Join(r.PrivateRoot(), "ca", fmt.Sprintf("%x", shaOwner(s.OwnerID)))
	for _, filename := range []string{"mitmproxy-ca.pem", "mitmproxy-ca-cert.pem"} {
		info, err := os.Stat(filepath.Join(dir, filename))
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatal("certificate fixture file is not private", err)
		}
	}
	raw, err := os.ReadFile(filepath.Join(dir, "mitmproxy-ca-cert.pem"))
	if err != nil {
		t.Fatal(err)
	}
	block, rest := pem.Decode(raw)
	if block == nil || block.Type != "CERTIFICATE" || string(block.Bytes) != string(der) || len(rest) != 0 {
		t.Fatal("public certificate includes unexpected content")
	}
}

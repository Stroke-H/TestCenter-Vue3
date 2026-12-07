package capture

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

type certificateRepository struct {
	Repository
	s       Session
	failure error
	audits  atomic.Int64
}

func (r *certificateRepository) Session(ctx context.Context, id, owner string) (Session, error) {
	if err := ctx.Err(); err != nil {
		return Session{}, err
	}
	if id != r.s.ID || owner != r.s.OwnerID {
		return Session{}, ErrNotFound
	}
	return r.s, nil
}
func (r *certificateRepository) Audit(_ context.Context, id, owner, action string) error {
	if r.failure != nil {
		return r.failure
	}
	if id != r.s.ID || owner != r.s.OwnerID || action != "download.certificate.mobile" {
		return ErrNotFound
	}
	r.audits.Add(1)
	return nil
}
func syntheticCertificate(t *testing.T, before, after time.Time, ca bool) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "synthetic capture CA"}, NotBefore: before, NotAfter: after, IsCA: ca, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return der
}
func certificateFixture(t *testing.T) (*Runtime, *certificateRepository, string, []byte) {
	t.Helper()
	s := Session{ID: uuid.NewString(), OwnerID: "synthetic-certificate-owner", ListenHost: "192.168.50.20", State: "running"}
	repo := &certificateRepository{s: s}
	r := NewRuntime("", repo)
	r.DataRoot = t.TempDir()
	r.workers[s.ID] = &Worker{session: s}
	dir := filepath.Join(r.SessionDir(s.ID), "conf")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	der := syntheticCertificate(t, time.Now().Add(-time.Hour), time.Now().AddDate(10, 0, 0), true)
	path := filepath.Join(dir, "mitmproxy-ca-cert.pem")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600); err != nil {
		t.Fatal(err)
	}
	return r, repo, path, der
}
func TestPublicCertificateExactMetadataAndPublicOnly(t *testing.T) {
	r, repo, _, der := certificateFixture(t)
	cert, err := r.PublicCertificate(context.Background(), repo.s)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(der)
	if cert.SHA256 != hex.EncodeToString(sum[:]) || cert.Subject != "synthetic capture CA" || string(cert.DER) != string(der) || cert.NotAfter.Before(time.Now().AddDate(9, 0, 0)) {
		t.Fatal("certificate metadata differs")
	}
	raw, _ := json.Marshal(cert)
	if strings.Contains(string(raw), "DER") || strings.Contains(string(raw), "PRIVATE") {
		t.Fatal("metadata exposes unexpected bytes")
	}
	other := repo.s
	other.OwnerID = "other-owner"
	if _, err = r.PublicCertificate(context.Background(), other); !errors.Is(err, ErrNotFound) {
		t.Fatal("wrong owner accepted")
	}
}
func TestPublicCertificateRejectsUnsafeContentsAndPaths(t *testing.T) {
	for _, kind := range []string{"missing", "private", "combined", "oversize", "invalid", "expired", "future", "not-ca", "linked-file", "linked-conf"} {
		t.Run(kind, func(t *testing.T) {
			r, repo, path, der := certificateFixture(t)
			pub := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
			var data []byte
			switch kind {
			case "missing":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			case "private":
				data = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("synthetic-not-a-key")})
			case "combined":
				data = append(pub, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("synthetic-not-a-key")})...)
			case "oversize":
				data = []byte(strings.Repeat("x", 16385))
			case "invalid":
				data = []byte("invalid certificate")
			case "expired":
				data = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: syntheticCertificate(t, time.Now().Add(-2*time.Hour), time.Now().Add(-time.Hour), true)})
			case "future":
				data = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: syntheticCertificate(t, time.Now().Add(time.Hour), time.Now().Add(2*time.Hour), true)})
			case "not-ca":
				data = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: syntheticCertificate(t, time.Now().Add(-time.Hour), time.Now().Add(time.Hour), false)})
			case "linked-file":
				target := filepath.Join(t.TempDir(), "public.pem")
				if err := os.WriteFile(target, pub, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, path); err != nil {
					t.Fatal(err)
				}
			case "linked-conf":
				dir := filepath.Dir(path)
				target := dir + "-original"
				if err := os.Rename(dir, target); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, dir); err != nil {
					t.Fatal(err)
				}
			}
			if data != nil {
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := r.PublicCertificate(context.Background(), repo.s); !errors.Is(err, ErrCertificate) {
				t.Fatal("unsafe certificate accepted", err)
			}
		})
	}
}
func TestDeviceCertificateOnlyLiveDeclaredPeerAndAudit(t *testing.T) {
	r, repo, _, der := certificateFixture(t)
	ctx := context.Background()
	for _, peer := range []string{"127.0.0.1", "192.168.50.21", "8.8.8.8", "::1", "invalid", ""} {
		if _, err := r.DeviceCertificate(ctx, repo.s.ID, peer); !errors.Is(err, ErrNotFound) {
			t.Fatal("unexpected peer accepted", peer, err)
		}
	}
	cert, err := r.DeviceCertificate(ctx, repo.s.ID, repo.s.ListenHost)
	if err != nil || string(cert.DER) != string(der) || repo.audits.Load() != 1 {
		t.Fatal("declared device failed", err)
	}
	if mapped, e := r.DeviceCertificate(ctx, repo.s.ID, "::ffff:"+repo.s.ListenHost); e != nil || string(mapped.DER) != string(der) || repo.audits.Load() != 2 {
		t.Fatal("ipv4-mapped ipv6 peer failed", e)
	}
	for _, state := range []string{"draft", "starting", "stopping", "stopped", "interrupted", "failed", "deleting"} {
		repo.s.State = state
		if _, err = r.DeviceCertificate(ctx, repo.s.ID, repo.s.ListenHost); !errors.Is(err, ErrNotFound) {
			t.Fatal("non-running state accepted", state, err)
		}
	}
	repo.s.State = "running"
	r.mu.Lock()
	delete(r.workers, repo.s.ID)
	r.mu.Unlock()
	if _, err = r.DeviceCertificate(ctx, repo.s.ID, repo.s.ListenHost); !errors.Is(err, ErrNotFound) {
		t.Fatal("inactive worker accepted", err)
	}
}
func TestDeviceCertificateFailureCancellationAndParallelReads(t *testing.T) {
	r, repo, _, _ := certificateFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.DeviceCertificate(ctx, repo.s.ID, repo.s.ListenHost); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled read accepted", err)
	}
	repo.failure = errors.New("synthetic audit unavailable")
	if _, err := r.DeviceCertificate(context.Background(), repo.s.ID, repo.s.ListenHost); err == nil {
		t.Fatal("audit failure ignored")
	}
	repo.failure = nil
	var group sync.WaitGroup
	for range 16 {
		group.Add(1)
		go func() {
			defer group.Done()
			if _, err := r.DeviceCertificate(context.Background(), repo.s.ID, repo.s.ListenHost); err != nil {
				t.Error(err)
			}
		}()
	}
	group.Wait()
	if repo.audits.Load() != 16 {
		t.Fatal("parallel reads not audited")
	}
	r.revoked.Store(true)
	if _, err := r.DeviceCertificate(context.Background(), repo.s.ID, repo.s.ListenHost); !errors.Is(err, ErrAuthority) {
		t.Fatal("revoked runtime accepted", err)
	}
}

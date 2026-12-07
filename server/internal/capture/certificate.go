package capture

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var ErrCertificate = errors.New("公开CA证书尚未生成、已过期或无法安全读取，请确认会话已启动")

type Certificate struct {
	Subject   string    `json:"subject"`
	SHA256    string    `json:"sha256"`
	NotBefore time.Time `json:"not_before"`
	NotAfter  time.Time `json:"not_after"`
	DER       []byte    `json:"-"`
}

// Read only the fixed public certificate file. A combined key/CA PEM or linked
// ancestor is rejected instead of ever being sent to a device.
func (r *Runtime) PublicCertificate(ctx context.Context, s Session) (Certificate, error) {
	if !validSessionID(s.ID) {
		return Certificate{}, ErrNotFound
	}
	fresh, err := r.Store.Session(ctx, s.ID, s.OwnerID)
	if err != nil {
		return Certificate{}, err
	}
	if fresh.State == "deleting" {
		return Certificate{}, ErrConflict
	}
	for _, dir := range []string{r.PrivateRoot(), filepath.Join(r.PrivateRoot(), "sessions"), r.SessionDir(s.ID), filepath.Join(r.SessionDir(s.ID), "conf")} {
		info, e := os.Lstat(dir)
		if e != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return Certificate{}, ErrCertificate
		}
	}
	path := filepath.Join(r.SessionDir(s.ID), "conf", "mitmproxy-ca-cert.pem")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 16384 {
		return Certificate{}, ErrCertificate
	}
	file, err := os.Open(path)
	if err != nil {
		return Certificate{}, ErrCertificate
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return Certificate{}, ErrCertificate
	}
	raw, err := io.ReadAll(io.LimitReader(file, 16385))
	if err != nil || len(raw) > 16384 {
		return Certificate{}, ErrCertificate
	}
	if err = ctx.Err(); err != nil {
		return Certificate{}, err
	}
	block, rest := pem.Decode(raw)
	if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 || strings.TrimSpace(string(rest)) != "" || strings.Contains(string(raw), "PRIVATE KEY") {
		return Certificate{}, ErrCertificate
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	now := time.Now()
	if err != nil || !cert.IsCA || !cert.BasicConstraintsValid || cert.KeyUsage&x509.KeyUsageCertSign == 0 || now.Before(cert.NotBefore) || !now.Before(cert.NotAfter) || cert.CheckSignatureFrom(cert) != nil {
		return Certificate{}, ErrCertificate
	}
	sum := sha256.Sum256(cert.Raw)
	return Certificate{Subject: cert.Subject.CommonName, SHA256: hex.EncodeToString(sum[:]), NotBefore: cert.NotBefore, NotAfter: cert.NotAfter, DER: cert.Raw}, nil
}

// An unauthenticated mobile download exposes public DER only, never session
// contents or control. Resolve an already-active worker, not a new global
// runtime, and use the socket peer rather than proxy-forwarded headers.
func (r *Runtime) DeviceCertificate(ctx context.Context, id, peer string) (Certificate, error) {
	ip := net.ParseIP(peer)
	var ip4 net.IP
	if ip != nil {
		ip4 = ip.To4()
	}
	if !validSessionID(id) || ip4 == nil || !ip4.IsPrivate() || ip4.IsLoopback() {
		return Certificate{}, ErrNotFound
	}
	r.mu.Lock()
	worker := r.workers[id]
	var s Session
	if worker != nil && !worker.stop {
		s = worker.session
	}
	r.mu.Unlock()
	if s.ID == "" || s.ListenHost != ip4.String() {
		return Certificate{}, ErrNotFound
	}
	if err := r.CheckAuthority(); err != nil {
		return Certificate{}, err
	}
	fresh, err := r.Store.Session(ctx, s.ID, s.OwnerID)
	if err != nil {
		return Certificate{}, err
	}
	if fresh.State != "running" || fresh.ListenHost != s.ListenHost {
		return Certificate{}, ErrNotFound
	}
	cert, err := r.PublicCertificate(ctx, fresh)
	if err != nil {
		return Certificate{}, err
	}
	if !r.IsActive(s.ID) {
		return Certificate{}, ErrNotFound
	}
	if err = r.Store.Audit(ctx, s.ID, s.OwnerID, "download.certificate.mobile"); err != nil {
		return Certificate{}, err
	}
	return cert, nil
}

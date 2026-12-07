package capture

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

var ErrBodyIntegrity = errors.New("正文长度或摘要校验未通过，已拒绝将其视为完整正文；原文件保留，请核对原始归档")
var ErrLegacyBody = errors.New("历史正文缺少有效完整性摘要，无法确认完整；原文件保留，请下载原始归档核对")

const (
	MaxBodyArtifactBytes   = 1024 * 1024
	MaxDecodedPreviewBytes = 256 * 1024
)

type BodyPreview struct {
	Text            string    `json:"text"`
	Base64          string    `json:"base64,omitempty"`
	State           BodyState `json:"state"`
	Truncated       bool      `json:"truncated"`
	RawBytes        int64     `json:"raw_bytes"`
	Integrity       string    `json:"integrity"`
	DecodedEncoding string    `json:"decoded_encoding,omitempty"`
	DecodedBytes    int64     `json:"decoded_bytes,omitempty"`
	DecodeWarning   string    `json:"decode_warning,omitempty"`
}

func readVerifiedBytes(ctx context.Context, path string, ref BodyRef) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if ref.SHA256 == "" {
		return nil, ErrLegacyBody
	}
	if !assetHashPattern.MatchString(ref.SHA256) || ref.State != BodyComplete || ref.RecordedBytes < 0 || ref.RecordedBytes > MaxBodyArtifactBytes || ref.RawBytes != ref.RecordedBytes {
		return nil, ErrBodyIntegrity
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != ref.RecordedBytes {
		return nil, ErrBodyIntegrity
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, ErrBodyIntegrity
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, ErrBodyIntegrity
	}
	data, err := io.ReadAll(io.LimitReader(file, MaxBodyArtifactBytes+1))
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil || int64(len(data)) != ref.RecordedBytes {
		return nil, ErrBodyIntegrity
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != ref.SHA256 {
		return nil, ErrBodyIntegrity
	}
	return data, nil
}

func formatPreviewBytes(data []byte, rawBytes int64, truncated bool) BodyPreview {
	result := BodyPreview{
		State:     BodyComplete,
		RawBytes:  rawBytes,
		Integrity: "sha256-verified",
		Truncated: truncated,
	}
	if utf8.Valid(data) && !strings.ContainsRune(string(data), 0) {
		result.Text = string(data)
	} else {
		result.Base64 = base64.StdEncoding.EncodeToString(data)
	}
	return result
}

func readVerifiedBody(ctx context.Context, path string, ref BodyRef) (BodyPreview, error) {
	data, err := readVerifiedBytes(ctx, path, ref)
	if err != nil {
		return BodyPreview{}, err
	}
	truncated := len(data) > 65536
	if truncated {
		data = data[:65536]
	}
	return formatPreviewBytes(data, ref.RawBytes, truncated), nil
}

func (r *Runtime) verifiedBodyPath(ctx context.Context, s Session, ref BodyRef) (string, error) {
	if !validSessionID(s.ID) || !regexpBodyID.MatchString(ref.ArtifactID) {
		return "", ErrNotFound
	}
	fresh, err := r.Store.Session(ctx, s.ID, s.OwnerID)
	if err != nil {
		return "", err
	}
	if fresh.State == "deleting" {
		return "", ErrConflict
	}
	for _, dir := range []string{r.PrivateRoot(), filepath.Join(r.PrivateRoot(), "sessions"), r.SessionDir(s.ID)} {
		info, e := os.Lstat(dir)
		if e != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", ErrBodyIntegrity
		}
	}
	if err = r.EnsureBody(ctx, s.ID, ref.ArtifactID); err != nil {
		return "", err
	}
	return filepath.Join(r.SessionDir(s.ID), ref.ArtifactID+".body"), nil
}

func (r *Runtime) ReadBodyPreview(ctx context.Context, s Session, ref BodyRef) (BodyPreview, error) {
	path, err := r.verifiedBodyPath(ctx, s, ref)
	if err != nil {
		return BodyPreview{}, err
	}
	return readVerifiedBody(ctx, path, ref)
}

func normalizeContentEncoding(header string) string {
	for _, part := range strings.Split(strings.ToLower(header), ",") {
		token := strings.TrimSpace(part)
		switch token {
		case "", "identity":
			continue
		case "x-gzip":
			return "gzip"
		case "gzip", "deflate", "br":
			return token
		default:
			return token
		}
	}
	return ""
}

func readLimitedDecompressed(reader io.Reader, limit int) ([]byte, bool, error) {
	out, err := io.ReadAll(io.LimitReader(reader, int64(limit)+1))
	if err != nil {
		return nil, false, err
	}
	if len(out) > limit {
		return out[:limit], true, nil
	}
	return out, false, nil
}

func decompressGzip(data []byte, limit int) ([]byte, bool, error) {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, false, err
	}
	defer gz.Close()
	return readLimitedDecompressed(gz, limit)
}

func decompressDeflate(data []byte, limit int) ([]byte, bool, error) {
	if z, err := zlib.NewReader(bytes.NewReader(data)); err == nil {
		defer z.Close()
		return readLimitedDecompressed(z, limit)
	}
	fl := flate.NewReader(bytes.NewReader(data))
	defer fl.Close()
	return readLimitedDecompressed(fl, limit)
}

func (r *Runtime) decompressBrotli(ctx context.Context, data []byte) ([]byte, bool, error) {
	if r.Root == "" {
		return nil, false, errors.New("runtime root unavailable")
	}
	pythonBin := filepath.Join(r.Root, ".runtime", "capture", "bin", "python")
	script := filepath.Join(r.Root, "tools", "capture", "decompress_preview.py")
	subCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(subCtx, pythonBin, "-B", script, "br")
	cmd.Stdin = bytes.NewReader(data)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "PYTHONDONTWRITEBYTECODE=1"}
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	err := cmd.Run()
	if err == nil {
		return stdout.Bytes(), false, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 3 && stdout.Len() > 0 {
		return stdout.Bytes(), true, nil
	}
	return nil, false, err
}

// ReadDecodedBodyPreview verifies the stored artifact SHA-256 and, when a
// supported HTTP Content-Encoding (br/gzip/deflate) is present, performs a
// bomb-bounded decompression for human-readable preview while leaving disk bytes untouched.
func (r *Runtime) ReadDecodedBodyPreview(ctx context.Context, s Session, ref BodyRef, contentEncoding string) (BodyPreview, error) {
	path, err := r.verifiedBodyPath(ctx, s, ref)
	if err != nil {
		return BodyPreview{}, err
	}
	raw, err := readVerifiedBytes(ctx, path, ref)
	if err != nil {
		return BodyPreview{}, err
	}
	encoding := normalizeContentEncoding(contentEncoding)
	if encoding == "" && len(raw) >= 2 && raw[0] == 0x1f && raw[1] == 0x8b {
		encoding = "gzip"
	}
	if encoding != "" && len(raw) > 0 {
		var decoded []byte
		var truncated bool
		var decodeErr error
		switch encoding {
		case "gzip":
			decoded, truncated, decodeErr = decompressGzip(raw, MaxDecodedPreviewBytes)
		case "deflate":
			decoded, truncated, decodeErr = decompressDeflate(raw, MaxDecodedPreviewBytes)
		case "br":
			decoded, truncated, decodeErr = r.decompressBrotli(ctx, raw)
		default:
			decodeErr = errors.New("unsupported encoding")
		}
		if decodeErr == nil {
			preview := formatPreviewBytes(decoded, ref.RawBytes, truncated)
			preview.DecodedEncoding = encoding
			preview.DecodedBytes = int64(len(decoded))
			return preview, nil
		}
		fallback := raw
		fallbackTrunc := len(fallback) > 65536
		if fallbackTrunc {
			fallback = fallback[:65536]
		}
		preview := formatPreviewBytes(fallback, ref.RawBytes, fallbackTrunc)
		preview.DecodeWarning = "响应声明 " + encoding + " 编码，预览自动解压未成功，已保留原始编码字节展示"
		return preview, nil
	}
	truncated := len(raw) > 65536
	if truncated {
		raw = raw[:65536]
	}
	return formatPreviewBytes(raw, ref.RawBytes, truncated), nil
}

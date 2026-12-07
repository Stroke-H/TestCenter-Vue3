package capture

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func bodyReference(raw []byte) BodyRef {
	sum := sha256.Sum256(raw)
	return BodyRef{ArtifactID: strings.Repeat("a", 32), State: BodyComplete, RawBytes: int64(len(raw)), RecordedBytes: int64(len(raw)), SHA256: hex.EncodeToString(sum[:])}
}
func TestBodyPreviewVerifiesBeyondVisiblePrefix(t *testing.T) {
	raw := bytes.Repeat([]byte("x"), 70000)
	ref := bodyReference(raw)
	path := filepath.Join(t.TempDir(), "fixture.body")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	value, err := readVerifiedBody(context.Background(), path, ref)
	if err != nil || len(value.Text) != 65536 || !value.Truncated || value.RawBytes != 70000 || value.Integrity != "sha256-verified" {
		t.Fatal(value, err)
	}
	raw[len(raw)-1] = 'y'
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = readVerifiedBody(context.Background(), path, ref); !errors.Is(err, ErrBodyIntegrity) {
		t.Fatal("corrupt tail accepted", err)
	}
	if info, err := os.Stat(path); err != nil || info.Size() != 70000 {
		t.Fatal("original file removed", err)
	}
}
func TestBodyPreviewEmptyBinaryAndParallelReads(t *testing.T) {
	for _, raw := range [][]byte{{}, {0, 255, 1}, []byte("中文内容")} {
		path := filepath.Join(t.TempDir(), "fixture.body")
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		ref := bodyReference(raw)
		var wg sync.WaitGroup
		for i := 0; i < 16; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				value, err := readVerifiedBody(context.Background(), path, ref)
				if err != nil || value.State != BodyComplete || value.Truncated {
					t.Error(value, err)
				}
				if len(raw) > 0 && raw[0] == 0 && value.Base64 != "AP8B" {
					t.Error("binary lost")
				}
			}()
		}
		wg.Wait()
	}
}
func TestBodyPreviewRejectsInvalidLegacyChangedAndLinkedFiles(t *testing.T) {
	raw := []byte("fixture")
	ref := bodyReference(raw)
	path := filepath.Join(t.TempDir(), "fixture.body")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	for name, modify := range map[string]func(*BodyRef){"legacy": func(v *BodyRef) { v.SHA256 = "" }, "digest": func(v *BodyRef) { v.SHA256 = strings.Repeat("0", 64) }, "size": func(v *BodyRef) { v.RecordedBytes++ }, "unrecorded": func(v *BodyRef) { v.State = BodyStreamed }, "huge": func(v *BodyRef) { v.RecordedBytes = MaxBodyArtifactBytes + 1; v.RawBytes = v.RecordedBytes }} {
		t.Run(name, func(t *testing.T) {
			value := ref
			modify(&value)
			_, err := readVerifiedBody(context.Background(), path, value)
			if err == nil {
				t.Fatal("invalid file accepted")
			}
			if name == "legacy" && !errors.Is(err, ErrLegacyBody) {
				t.Fatal(err)
			}
		})
	}
	link := filepath.Join(t.TempDir(), "link.body")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if _, err := readVerifiedBody(context.Background(), link, ref); !errors.Is(err, ErrBodyIntegrity) {
		t.Fatal("link accepted", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := readVerifiedBody(ctx, path, ref); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

type bodyOwnerRepository struct {
	Repository
	s Session
}

func (r bodyOwnerRepository) Session(_ context.Context, id, owner string) (Session, error) {
	if id != r.s.ID || owner != r.s.OwnerID {
		return Session{}, ErrNotFound
	}
	return r.s, nil
}
func TestBodyReadOwnershipAndAncestorSafety(t *testing.T) {
	s := Session{ID: uuid.NewString(), OwnerID: "synthetic-owner", State: "stopped"}
	r := NewRuntime("", bodyOwnerRepository{s: s})
	r.DataRoot = t.TempDir()
	raw := []byte("fixture")
	ref := bodyReference(raw)
	if err := os.MkdirAll(r.SessionDir(s.ID), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.SessionDir(s.ID), ref.ArtifactID+".body"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ReadBodyPreview(context.Background(), s, ref); err != nil {
		t.Fatal(err)
	}
	other := s
	other.OwnerID = "not-owner"
	if _, err := r.ReadBodyPreview(context.Background(), other, ref); err != ErrNotFound {
		t.Fatal("cross-owner accepted", err)
	}
	target := filepath.Join(t.TempDir(), "original-session")
	if err := os.Rename(r.SessionDir(s.ID), target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, r.SessionDir(s.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ReadBodyPreview(context.Background(), s, ref); !errors.Is(err, ErrBodyIntegrity) {
		t.Fatal("linked ancestor accepted", err)
	}
}
func TestFlowSummaryProjectionBoundedAndPreservesDetail(t *testing.T) {
	source := map[string]any{"id": "fixture", "kind": "unknown", "native_type": "future-protocol", "url": strings.Repeat("<中", 4000), "method": "GET", "error": strings.Repeat("<bad>", 2000), "request_headers": []any{map[string]string{"name": "Authorization", "value": "SECRET"}}, "extensions": map[string]string{"future": "SECRET"}, "unknown_heavy": strings.Repeat("SECRET", 12000), "messages": []any{map[string]string{"content": "SECRET"}}}
	raw, _ := json.Marshal(source)
	before := append([]byte(nil), raw...)
	summary, err := projectFlowSummary(raw)
	if err != nil || len(summary) > MaxFlowSummaryBytes {
		t.Fatal(len(summary), err)
	}
	if bytes.Contains(summary, []byte("SECRET")) || !bytes.Equal(raw, before) {
		t.Fatal("projection leaked details or modified source")
	}
	var value map[string]any
	if json.Unmarshal(summary, &value) != nil || value["url_truncated"] != true || value["error_truncated"] != true || value["native_type"] != "future-protocol" {
		t.Fatal(string(summary))
	}
	again, err := projectFlowSummary(summary)
	if err != nil || !bytes.Equal(again, summary) {
		t.Fatal("legacy read projection is not stable", err)
	}
}
func TestFlowSummaryProjectionRejectsUnsupportedPayload(t *testing.T) {
	for _, raw := range []string{`{}`, `null`, `[]`, `{"id":"f","kind":"future"}`, `{"id":"f","kind":"http","message_count":"many"}`, strings.Repeat(" ", MaxEventBytes+1)} {
		if _, err := projectFlowSummary(json.RawMessage(raw)); err == nil {
			t.Fatal("invalid summary accepted")
		}
	}
}

func TestReadDecodedBodyPreviewGzipDeflateAndBombLimit(t *testing.T) {
	var gzBuf bytes.Buffer
	gz := gzip.NewWriter(&gzBuf)
	want := []byte(`{"code":0,"chapter":"E16","ok":true}`)
	if _, err := gz.Write(want); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	var flBuf bytes.Buffer
	fl, _ := flate.NewWriter(&flBuf, flate.DefaultCompression)
	_, _ = fl.Write(want)
	_ = fl.Close()

	var bombBuf bytes.Buffer
	bombWriter := gzip.NewWriter(&bombBuf)
	_, _ = bombWriter.Write(bytes.Repeat([]byte("A"), MaxDecodedPreviewBytes+2048))
	_ = bombWriter.Close()

	for name, tc := range map[string]struct {
		raw      []byte
		encoding string
		wantText string
		wantTrun bool
	}{
		"gzip":         {gzBuf.Bytes(), "gzip", string(want), false},
		"deflate":      {flBuf.Bytes(), "deflate", string(want), false},
		"gzip_bomb":    {bombBuf.Bytes(), "gzip", strings.Repeat("A", MaxDecodedPreviewBytes), true},
	} {
		t.Run(name, func(t *testing.T) {
			s := Session{ID: uuid.NewString(), OwnerID: "synthetic-owner", State: "stopped"}
			ref := bodyReference(tc.raw)
			r := NewRuntime("", bodyOwnerRepository{s: s})
			r.DataRoot = t.TempDir()
			if err := privateDir(r.SessionDir(s.ID)); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(r.SessionDir(s.ID), ref.ArtifactID+".body"), tc.raw, 0600); err != nil {
				t.Fatal(err)
			}
			got, err := r.ReadDecodedBodyPreview(context.Background(), s, ref, tc.encoding)
			if err != nil {
				t.Fatal(err)
			}
			if got.DecodedEncoding != tc.encoding || got.Truncated != tc.wantTrun || got.Text != tc.wantText {
				t.Fatalf("unexpected decoded preview: enc=%q trunc=%v len=%d", got.DecodedEncoding, got.Truncated, len(got.Text))
			}
		})
	}
}

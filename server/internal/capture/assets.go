package capture

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"github.com/google/uuid"
	"io"
	"mime"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const MaxMockBytes = 1024 * 1024

var assetIDPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)
var assetHashPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

type RuleAsset struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	MIME   string `json:"mime"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

func validateAsset(a *RuleAsset) error {
	if a == nil || !assetIDPattern.MatchString(a.ID) || !assetHashPattern.MatchString(a.SHA256) || a.Size < 0 || a.Size > MaxMockBytes || len(a.Name) > 160 || strings.ContainsAny(a.Name, "/\\\x00\r\n") || len(a.MIME) > 160 || strings.ContainsAny(a.MIME, "\r\n\x00") {
		return fmt.Errorf("Mock文件引用不合法")
	}
	if _, _, err := mime.ParseMediaType(a.MIME); err != nil {
		return fmt.Errorf("Mock文件Content-Type不合法")
	}
	return nil
}
func (r *Runtime) readAsset(id string, a *RuleAsset) ([]byte, error) {
	if !validSessionID(id) || validateAsset(a) != nil {
		return nil, fmt.Errorf("Mock文件引用不合法")
	}
	dir := filepath.Join(r.SessionDir(id), "resources")
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("Mock资源目录不可用")
	}
	path := filepath.Join(dir, a.ID+".mock")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != a.Size {
		return nil, fmt.Errorf("Mock文件缺失或已变化，请重新上传")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("Mock文件读取失败")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, MaxMockBytes+1))
	if err != nil {
		return nil, fmt.Errorf("Mock文件读取失败")
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != a.SHA256 {
		return nil, fmt.Errorf("Mock文件校验失败，请重新上传")
	}
	return data, nil
}
func (r *Runtime) validateAssets(id string, doc RuleDocument) error {
	for _, rule := range doc.Rules {
		if rule.Kind == "mock_file" {
			if _, err := r.readAsset(id, rule.Asset); err != nil {
				return err
			}
		}
	}
	return nil
}
func (r *Runtime) UploadAsset(ctx context.Context, s Session, name, contentType string, source io.Reader) (RuleAsset, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	current, err := r.Store.Session(ctx, s.ID, s.OwnerID)
	if err != nil {
		return RuleAsset{}, err
	}
	if current.State != "draft" {
		return RuleAsset{}, ErrConflict
	}
	data, err := io.ReadAll(io.LimitReader(source, MaxMockBytes+1))
	if err != nil || len(data) > MaxMockBytes {
		return RuleAsset{}, fmt.Errorf("Mock文件最多1 MiB")
	}
	sum := sha256.Sum256(data)
	asset := RuleAsset{ID: strings.ReplaceAll(uuid.NewString(), "-", ""), Name: name, MIME: contentType, Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}
	if err := validateAsset(&asset); err != nil {
		return RuleAsset{}, err
	}
	if err := r.checkDisk(int64(len(data))); err != nil {
		return RuleAsset{}, err
	}
	dir := filepath.Join(r.SessionDir(s.ID), "resources")
	if err := privateDir(dir); err != nil {
		return RuleAsset{}, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return RuleAsset{}, err
	}
	total := int64(len(data))
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			return RuleAsset{}, err
		}
		total += info.Size()
	}
	if total > 8*MaxMockBytes {
		return RuleAsset{}, fmt.Errorf("该会话Mock资源已达8 MiB，请复制当前配置到新会话")
	}
	if err := r.Store.Audit(ctx, s.ID, s.OwnerID, "asset.upload"); err != nil {
		return RuleAsset{}, err
	}
	target := filepath.Join(dir, asset.ID+".mock")
	file, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return RuleAsset{}, err
	}
	_, err = file.Write(data)
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		_ = os.Remove(target)
		return RuleAsset{}, fmt.Errorf("Mock文件保存失败")
	}
	return asset, nil
}

// Only referenced assets are copied. SQL cloning remains atomic; no arbitrary server paths.
func (r *Runtime) CloneSession(ctx context.Context, target Session) error {
	if !validSessionID(target.ID) || !validSessionID(target.SourceSessionID) {
		return ErrNotFound
	}
	if _, err := os.Lstat(r.SessionDir(target.ID)); !os.IsNotExist(err) {
		return ErrConflict
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	doc, err := r.Store.Rules(ctx, target.SourceSessionID, target.OwnerID)
	if err != nil {
		return err
	}
	var extra int64
	counted := map[string]bool{}
	for _, rule := range doc.Rules {
		if rule.Kind == "mock_file" {
			if err := validateAsset(rule.Asset); err != nil {
				return err
			}
			if !counted[rule.Asset.ID] {
				extra += rule.Asset.Size
				counted[rule.Asset.ID] = true
			}
		}
	}
	if err := r.checkDisk(extra); err != nil {
		return err
	}
	created := []string{}
	committed := false
	defer func() {
		if !committed {
			for _, path := range created {
				_ = os.Remove(path)
			}
			_ = os.Remove(filepath.Join(r.SessionDir(target.ID), "resources"))
			_ = os.Remove(r.SessionDir(target.ID))
		}
	}()
	seen := map[string]bool{}
	for _, rule := range doc.Rules {
		if rule.Kind != "mock_file" {
			continue
		}
		data, err := r.readAsset(target.SourceSessionID, rule.Asset)
		if err != nil {
			return err
		}
		if seen[rule.Asset.ID] {
			continue
		}
		seen[rule.Asset.ID] = true
		dir := filepath.Join(r.SessionDir(target.ID), "resources")
		if err := privateDir(dir); err != nil {
			return err
		}
		path := filepath.Join(dir, rule.Asset.ID+".mock")
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		created = append(created, path)
		_, err = file.Write(data)
		if err == nil {
			err = file.Sync()
		}
		closeErr := file.Close()
		if err != nil || closeErr != nil {
			return fmt.Errorf("复制Mock文件失败")
		}
	}
	if err := r.Store.Create(ctx, target); err != nil {
		return err
	}
	committed = true
	return nil
}

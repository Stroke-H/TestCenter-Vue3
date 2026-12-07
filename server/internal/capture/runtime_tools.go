package capture

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
)

var harTempName = regexp.MustCompile(`^capture\.har\.tmp-[a-f0-9]{32}$`)

func (r *Runtime) SaveConfiguration(ctx context.Context, s Session, doc RuleDocument) (RuleDocument, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.validateExecutionFeatures(ctx, s, doc); err != nil {
		return RuleDocument{}, err
	}
	if err := r.validateAssets(s.ID, doc); err != nil {
		return RuleDocument{}, err
	}
	return r.Store.SaveRules(ctx, s.ID, s.OwnerID, doc)
}

func (r *Runtime) ValidateNativeRules(ctx context.Context, doc RuleDocument) error {
	if err := ValidateRules(doc); err != nil {
		return err
	}
	raw, _ := json.Marshal(doc)
	command := exec.CommandContext(ctx, filepath.Join(r.Root, ".runtime", "capture", "bin", "python"), "-B", filepath.Join(r.Root, "tools", "capture", "validate_rules.py"))
	command.Stdin = bytes.NewReader(raw)
	command.Env = []string{"PATH=" + os.Getenv("PATH"), "PYTHONDONTWRITEBYTECODE=1"}
	if _, err := command.Output(); err != nil {
		return fmt.Errorf("规则无法由当前原生引擎解析（或验证超时）")
	}
	return nil
}
func (r *Runtime) ExportHAR(ctx context.Context, id string) (string, error) {
	if !validSessionID(id) {
		return "", ErrNotFound
	}
	if !r.exportMu.TryLock() {
		return "", fmt.Errorf("已有HAR导出正在执行，请稍后重试")
	}
	defer r.exportMu.Unlock()
	if r.IsActive(id) {
		return "", ErrConflict
	}
	original := filepath.Join(r.SessionDir(id), "original.har")
	if info, e := os.Lstat(original); e == nil && info.Mode().IsRegular() {
		return original, nil
	}
	source := filepath.Join(r.SessionDir(id), "native.mitm")
	info, err := os.Lstat(source)
	if err != nil || !info.Mode().IsRegular() {
		return "", ErrNotFound
	}
	target := filepath.Join(r.SessionDir(id), "capture.har")
	// CommandContext may kill Python before its finally block. Only remove our generated HAR derivatives.
	defer func() {
		items, _ := os.ReadDir(r.SessionDir(id))
		for _, item := range items {
			if harTempName.MatchString(item.Name()) && item.Type().IsRegular() {
				_ = os.Remove(filepath.Join(r.SessionDir(id), item.Name()))
			}
		}
	}()
	command := exec.CommandContext(ctx, filepath.Join(r.Root, ".runtime", "capture", "bin", "python"), "-B", filepath.Join(r.Root, "tools", "capture", "export_archive.py"), source, target)
	command.Env = []string{"PATH=" + os.Getenv("PATH"), "PYTHONDONTWRITEBYTECODE=1"}
	if err := command.Run(); err != nil {
		return "", fmt.Errorf("HAR导出失败或超过时长/大小限制，请下载原生归档")
	}
	return target, nil
}

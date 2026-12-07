package capture

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

type StorageUsage struct {
	HostBytes    int64  `json:"host_bytes"`
	HostFiles    int    `json:"host_files"`
	VolumeBytes  *int64 `json:"volume_bytes"`
	VolumeState  string `json:"volume_state"`
	Flows        int    `json:"flows"`
	Events       int    `json:"events"`
	RuleVersions int    `json:"rule_versions"`
}
type lifecycleStore interface {
	StorageCounts(context.Context, Session) (StorageUsage, error)
	BeginReclaim(context.Context, Session) error
	FinishReclaim(context.Context, Session) error
}

type sessionManageStore interface {
	DeleteDraft(context.Context, Session) error
	PrepareRestart(context.Context, Session) (Session, error)
}

func reclaimable(state string) bool {
	return state == "stopped" || state == "failed" || state == "interrupted" || state == "deleting"
}

// Check every ancestor as well as entries. Never follow links or accept special
// files, even when the directory belongs to an interrupted native worker.
func (r *Runtime) sessionUsage(ctx context.Context, id string) (StorageUsage, error) {
	var value StorageUsage
	if !validSessionID(id) {
		return value, ErrNotFound
	}
	for _, dir := range []string{r.PrivateRoot(), filepath.Join(r.PrivateRoot(), "sessions"), r.SessionDir(id)} {
		info, err := os.Lstat(dir)
		if errors.Is(err, os.ErrNotExist) {
			return value, nil
		}
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return value, fmt.Errorf("会话目录不安全或不可读取")
		}
	}
	err := filepath.WalkDir(r.SessionDir(id), func(_ string, entry fs.DirEntry, e error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if e != nil {
			return e
		}
		info, e := entry.Info()
		if e != nil {
			return e
		}
		if entry.IsDir() {
			return nil
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("会话含链接或特殊文件，已拒绝处理")
		}
		value.HostFiles++
		value.HostBytes += info.Size()
		if value.HostFiles > 100000 {
			return fmt.Errorf("会话文件数量超出检查上限")
		}
		return nil
	})
	return value, err
}
func (c ContainerConfig) resourceExists(ctx context.Context, kind, name string) (bool, error) {
	args := []string{kind, "ls", "--format", "{{.Names}}"}
	if kind == "container" {
		args = []string{"container", "ls", "-a", "--format", "{{.Names}}"}
	}
	if kind == "volume" {
		args = []string{"volume", "ls", "--format", "{{.Name}}"}
	}
	if kind == "network" {
		args = []string{"network", "ls", "--format", "{{.Name}}"}
	}
	args = append(args, "--filter", "name="+name)
	raw, err := c.command(ctx, args...).Output()
	if err != nil {
		return false, fmt.Errorf("专用抓包引擎不可达，未确认资源状态")
	}
	for _, line := range strings.Fields(string(raw)) {
		if line == name {
			return true, nil
		}
	}
	return false, nil
}
func (c ContainerConfig) volumeUsage(ctx context.Context, id string) (*int64, string) {
	name := captureVolumeName(id)
	exists, err := c.resourceExists(ctx, "volume", name)
	if err != nil {
		return nil, "unavailable"
	}
	if !exists {
		return nil, "absent"
	}
	raw, err := c.command(ctx, "volume", "inspect", "--format", "{{.Mountpoint}}", name).Output()
	mount := "/var/lib/docker/volumes/" + name + "/_data"
	if err != nil || strings.TrimSpace(string(raw)) != mount {
		return nil, "unavailable"
	}
	raw, err = c.guest(ctx, "du", "-sb", "--", mount).Output()
	fields := strings.Fields(string(raw))
	if err != nil || len(fields) != 2 || fields[1] != mount {
		return nil, "unavailable"
	}
	size, err := strconv.ParseInt(fields[0], 10, 64)
	if err != nil || size < 0 {
		return nil, "unavailable"
	}
	return &size, "measured"
}
func (r *Runtime) StorageUsage(ctx context.Context, s Session) (StorageUsage, error) {
	fresh, err := r.Store.Session(ctx, s.ID, s.OwnerID)
	if err != nil {
		return StorageUsage{}, err
	}
	store, ok := r.Store.(lifecycleStore)
	if !ok {
		return StorageUsage{}, ErrConflict
	}
	usage, err := store.StorageCounts(ctx, fresh)
	if err != nil {
		return usage, err
	}
	host, err := r.sessionUsage(ctx, s.ID)
	if err != nil {
		return usage, err
	}
	usage.HostBytes, usage.HostFiles = host.HostBytes, host.HostFiles
	config := ContainerConfig{DockerHost: CaptureDockerHost}
	usage.VolumeBytes, usage.VolumeState = config.volumeUsage(ctx, s.ID)
	return usage, nil
}
func (c ContainerConfig) reclaim(ctx context.Context, id string) error {
	if !validSessionID(id) {
		return ErrNotFound
	}
	name := captureContainerName(id)
	networkExists, networkErr := c.resourceExists(ctx, "network", name)
	if networkErr != nil {
		return networkErr
	}
	if networkExists {
		raw, e := c.command(ctx, "network", "inspect", "--format", `{{index .Labels "testcenter.capture.session"}}`, name).Output()
		if e != nil || strings.TrimSpace(string(raw)) != id {
			return fmt.Errorf("隔离网络身份不符，拒绝回收")
		}
	}
	exists, err := c.resourceExists(ctx, "container", name)
	if err != nil {
		return err
	}
	if exists {
		raw, e := c.command(ctx, "inspect", "--format", `{{.State.Running}}|{{index .Config.Labels "testcenter.capture.session"}}`, name).Output()
		if e != nil || strings.TrimSpace(string(raw)) != "false|"+id {
			return fmt.Errorf("容器仍在运行或身份不符，拒绝回收")
		}
		if c.command(ctx, "container", "rm", name).Run() != nil {
			return fmt.Errorf("容器回收失败，可稍后重试")
		}
	}
	// detachNetwork is idempotent for already-stopped sessions. Verify resource
	// removal afterwards; daemon errors must never be interpreted as absence.
	c.detachNetwork(id)
	for _, item := range []struct{ kind, name string }{{"volume", captureVolumeName(id)}, {"network", name}} {
		exists, err = c.resourceExists(ctx, item.kind, item.name)
		if err != nil {
			return err
		}
		if exists && c.command(ctx, item.kind, "rm", item.name).Run() != nil {
			return fmt.Errorf("隔离卷或网络回收失败，可稍后重试")
		}
		exists, err = c.resourceExists(ctx, item.kind, item.name)
		if err != nil {
			return err
		}
		if exists {
			return ErrConflict
		}
	}
	return nil
}
func (r *Runtime) Reclaim(ctx context.Context, s Session) error {
	if err := r.CheckAuthority(); err != nil {
		return err
	}
	if !r.exportMu.TryLock() {
		return fmt.Errorf("导入、导出或归档检查进行中，请稍后回收")
	}
	defer r.exportMu.Unlock()
	initial, err := r.Store.Session(ctx, s.ID, s.OwnerID)
	if err != nil {
		return err
	}
	if !reclaimable(initial.State) {
		return ErrConflict
	}
	if _, err := r.sessionUsage(ctx, s.ID); err != nil {
		return err
	}
	store, ok := r.Store.(lifecycleStore)
	if !ok {
		return ErrConflict
	}
	err = func() error {
		r.mu.Lock()
		defer r.mu.Unlock()
		fresh, err := r.Store.Session(ctx, s.ID, s.OwnerID)
		if err != nil {
			return err
		}
		if !reclaimable(fresh.State) || r.workers[s.ID] != nil {
			return ErrConflict
		}
		return store.BeginReclaim(ctx, fresh)
	}()
	if err != nil {
		return err
	}
	// Persistent 'deleting' state survives partial failures; all ordinary API
	// operations reject it. No unrelated directories, shared CA or audit rows.
	config := ContainerConfig{DockerHost: CaptureDockerHost}
	if err = config.reclaim(ctx, s.ID); err != nil {
		return err
	}
	if _, err = r.sessionUsage(ctx, s.ID); err != nil {
		return err
	}
	if err = os.RemoveAll(r.SessionDir(s.ID)); err != nil {
		return fmt.Errorf("本机会话目录回收失败，可稍后重试")
	}
	return store.FinishReclaim(ctx, s)
}

// Delete removes either a never-started draft session or a reclaimable terminal session.
func (r *Runtime) Delete(ctx context.Context, s Session) error {
	if err := r.CheckAuthority(); err != nil {
		return err
	}
	initial, err := r.Store.Session(ctx, s.ID, s.OwnerID)
	if err != nil {
		return err
	}
	if initial.State != "draft" {
		return r.Reclaim(ctx, s)
	}
	if !r.exportMu.TryLock() {
		return fmt.Errorf("导入、导出或归档检查进行中，请稍后删除")
	}
	defer r.exportMu.Unlock()
	store, ok := r.Store.(sessionManageStore)
	if !ok {
		return ErrConflict
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	fresh, err := r.Store.Session(ctx, s.ID, s.OwnerID)
	if err != nil {
		return err
	}
	if fresh.State != "draft" || r.workers[s.ID] != nil {
		return ErrConflict
	}
	if _, err = r.sessionUsage(ctx, s.ID); err != nil {
		return err
	}
	if err = os.RemoveAll(r.SessionDir(s.ID)); err != nil {
		return fmt.Errorf("本机会话目录删除失败，可稍后重试")
	}
	return store.DeleteDraft(ctx, fresh)
}

type ArchiveCheck struct {
	Version       string         `json:"version"`
	SessionID     string         `json:"session_id"`
	Name          string         `json:"name"`
	SHA256        string         `json:"sha256"`
	Bytes         int64          `json:"bytes"`
	Records       int            `json:"records"`
	Protocols     map[string]int `json:"protocols"`
	MissingBodies int            `json:"missing_bodies"`
	Health        string         `json:"health"`
}

func (r *Runtime) VerifyArchive(ctx context.Context, s Session, name string) (ArchiveCheck, error) {
	result := ArchiveCheck{Version: "capture-integrity.v1", SessionID: s.ID, Name: name, Health: "unknown"}
	if name != "native.mitm" && name != "native-edited.mitm" {
		return result, ErrConflict
	}
	if !r.exportMu.TryLock() {
		return result, fmt.Errorf("已有导入、导出或归档检查正在执行")
	}
	defer r.exportMu.Unlock()
	fresh, err := r.Store.Session(ctx, s.ID, s.OwnerID)
	if err != nil {
		return result, err
	}
	if !reclaimable(fresh.State) || fresh.State == "deleting" || r.IsActive(s.ID) {
		return result, ErrConflict
	}
	if _, err = r.sessionUsage(ctx, s.ID); err != nil {
		return result, err
	}
	if err = r.EnsureArchive(ctx, s.ID, name); err != nil {
		return result, err
	}
	path := filepath.Join(r.SessionDir(s.ID), name)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 512*1024*1024 {
		return result, fmt.Errorf("归档不可用或超过512 MiB")
	}
	file, err := os.Open(path)
	if err != nil {
		return result, err
	}
	defer file.Close()
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(file, 512*1024*1024+1))
	if err != nil || n != info.Size() {
		return result, fmt.Errorf("归档读取不完整")
	}
	command := exec.CommandContext(ctx, filepath.Join(r.Root, ".runtime", "capture", "bin", "python"), "-B", filepath.Join(r.Root, "tools", "capture", "verify_archive.py"), path)
	command.Env = []string{"PATH=/usr/bin:/bin", "PYTHONDONTWRITEBYTECODE=1"}
	raw, err := command.Output()
	if err != nil || len(raw) > 4096 {
		return result, fmt.Errorf("归档解析失败、损坏或超出检查资源预算")
	}
	if json.Unmarshal(raw, &result) != nil {
		return result, ErrConflict
	}
	after, err := os.Lstat(path)
	if err != nil || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) {
		return result, fmt.Errorf("检查期间归档发生变化，请重试")
	}
	result.Version = "capture-integrity.v1"
	result.SessionID = s.ID
	result.Name = name
	result.SHA256 = hex.EncodeToString(hash.Sum(nil))
	result.Bytes = n
	result.Health = "unknown"
	healthPath := filepath.Join(r.SessionDir(s.ID), "health.json")
	if h, e := os.Lstat(healthPath); e == nil && h.Mode().IsRegular() && h.Size() <= 4096 {
		raw, e := os.ReadFile(healthPath)
		var health struct {
			Complete bool   `json:"complete"`
			Warning  string `json:"warning"`
		}
		if e == nil && json.Unmarshal(raw, &health) == nil {
			result.Health = "incomplete"
			if health.Complete && health.Warning == "" {
				result.Health = "complete"
			}
		}
	}
	if err = r.Store.Audit(ctx, s.ID, s.OwnerID, "archive.verify"); err != nil {
		return result, err
	}
	return result, nil
}

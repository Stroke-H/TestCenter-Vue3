package capture

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func (r *Runtime) checkDisk(extra int64) error {
	total := extra
	return filepath.WalkDir(r.PrivateRoot(), func(_ string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, os.ErrNotExist) {
				return nil
			}
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("抓包私有目录含不安全的符号链接")
		}
		if !entry.IsDir() {
			info, err := entry.Info()
			if err != nil {
				return err
			}
			total += info.Size()
		}
		if total > 4*1024*1024*1024 {
			return ErrQuota
		}
		return nil
	})
}

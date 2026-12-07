package capture

import (
	"context"
	"errors"
	"time"
)

var ErrAuthority = errors.New("抓包控制租约已失效，请加载后端后重新创建会话")

// Independent of browser polling. A canceled caller must not revoke a valid lease.
func (r *Runtime) CheckAuthority() error {
	if r.revoked.Load() {
		return ErrAuthority
	}
	if r.Authority == nil {
		return nil
	}
	r.authorityMu.Lock()
	defer r.authorityMu.Unlock()
	if r.revoked.Load() {
		return ErrAuthority
	}
	// Share one bounded verification per second instead of a SQL query per flow.
	if !r.authorityChecked.IsZero() && time.Since(r.authorityChecked) < time.Second {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := r.Authority(ctx); err != nil {
		if r.revoked.CompareAndSwap(false, true) {
			go func() {
				r.mu.Lock()
				ids := make([]string, 0, len(r.workers))
				for id := range r.workers {
					ids = append(ids, id)
				}
				r.mu.Unlock()
				for _, id := range ids {
					_ = r.Stop(id)
				}
			}()
		}
		return ErrAuthority
	}
	if r.revoked.Load() {
		return ErrAuthority
	}
	r.authorityChecked = time.Now()
	return nil
}

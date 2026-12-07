package capture

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestAuthoritySamplingIsBoundedAndRevocationPermanent(t *testing.T) {
	r := NewRuntime("", nil)
	var calls atomic.Int32
	r.Authority = func(context.Context) error { calls.Add(1); return nil }
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := r.CheckAuthority(); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatal("lease queried per flow instead of bounded sampling")
	}
	r.authorityMu.Lock()
	r.authorityChecked = time.Now().Add(-2 * time.Second)
	r.authorityMu.Unlock()
	r.Authority = func(context.Context) error { return errors.New("synthetic lost authority") }
	if r.CheckAuthority() != ErrAuthority {
		t.Fatal("lost authority accepted")
	}
	if r.CheckAuthority() != ErrAuthority {
		t.Fatal("revoked runtime reused")
	}
}
func TestManagedAssetContractRejectsPathsAndHeaders(t *testing.T) {
	asset := RuleAsset{ID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", SHA256: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Name: "fixture.bin", MIME: "application/octet-stream", Size: 1}
	for _, change := range []func(*RuleAsset){
		func(a *RuleAsset) { a.ID = "../outside" }, func(a *RuleAsset) { a.Name = "../../private" },
		func(a *RuleAsset) { a.MIME = "text/plain\r\nX-Fake: value" }, func(a *RuleAsset) { a.Size = MaxMockBytes + 1 },
		func(a *RuleAsset) { a.SHA256 = "unknown" },
	} {
		copy := asset
		change(&copy)
		if validateAsset(&copy) == nil {
			t.Fatal("unsafe resource metadata accepted")
		}
	}
}

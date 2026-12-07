package capture

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// Inspect uses the authenticated existing worker bridge, not mitmweb's arbitrary
// command/option/file endpoints. The service must resolve an owned session first.
func (r *Runtime) Inspect(ctx context.Context, s Session, flowID string) (json.RawMessage, error) {
	if len(flowID) > 128 {
		return nil, fmt.Errorf("流量ID过长")
	}
	// Recheck ownership here too: internal callers cannot pass an invented owner.
	owned, err := r.Store.Session(ctx, s.ID, s.OwnerID)
	if err != nil {
		return nil, err
	}
	if !r.IsActive(owned.ID) {
		return nil, ErrConflict
	}
	doc, err := r.Store.Rules(ctx, owned.ID, owned.OwnerID)
	if err != nil {
		return nil, err
	}
	raw, err := r.Control(ctx, owned.ID, "expert.inspect", map[string]string{"flow_id": flowID})
	if err != nil {
		return nil, err
	}
	return verifyInspection(raw, doc)
}

func verifyInspection(raw json.RawMessage, doc RuleDocument) (json.RawMessage, error) {
	if len(raw) > 96*1024 {
		return nil, fmt.Errorf("原生检查结果超出限制")
	}
	var result map[string]json.RawMessage
	if err := json.Unmarshal(raw, &result); err != nil || result == nil {
		return nil, fmt.Errorf("原生检查结果不完整")
	}
	var digest string
	var revision uint64
	var readOnly bool
	var managedChanged bool
	if value, ok := result["managed_rules_changed"]; ok && json.Unmarshal(value, &managedChanged) != nil {
		return nil, fmt.Errorf("运行规则状态不完整")
	}
	if json.Unmarshal(result["rules_sha256"], &digest) != nil || json.Unmarshal(result["revision"], &revision) != nil || json.Unmarshal(result["read_only"], &readOnly) != nil || !readOnly {
		return nil, fmt.Errorf("原生检查结果不完整")
	}
	encoded, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	expected := sha256.Sum256(encoded)
	matched := revision == doc.Revision && digest == hex.EncodeToString(expected[:]) && !managedChanged
	result["rules_match"], _ = json.Marshal(matched)
	// Mismatch is visible, never silently overwritten in either direction.
	result["stored_revision"], _ = json.Marshal(doc.Revision)
	return json.Marshal(result)
}

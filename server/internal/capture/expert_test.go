package capture

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

func TestInspectionMatchesExactRuleBytesWithoutDisclosingValues(t *testing.T) {
	doc := EmptyRules()
	doc.Revision = 7
	doc.Variables["fixture"] = "not-returned-in-inspection"
	encoded, _ := json.Marshal(doc)
	hash := sha256.Sum256(encoded)
	payload := map[string]any{"read_only": true, "revision": doc.Revision, "rules_sha256": hex.EncodeToString(hash[:])}
	for _, matches := range []bool{true, false} {
		if !matches {
			payload["revision"] = 8
		}
		raw, _ := json.Marshal(payload)
		result, err := verifyInspection(raw, doc)
		if err != nil {
			t.Fatal(err)
		}
		var value struct {
			Match  bool   `json:"rules_match"`
			Stored uint64 `json:"stored_revision"`
		}
		json.Unmarshal(result, &value)
		if value.Match != matches || value.Stored != 7 || strings.Contains(string(result), doc.Variables["fixture"]) {
			t.Fatal("incorrect or leaking inspection", string(result))
		}
	}
	payload["revision"] = doc.Revision
	payload["managed_rules_changed"] = true
	rawChanged, _ := json.Marshal(payload)
	changedResult, changedErr := verifyInspection(rawChanged, doc)
	if changedErr != nil || !strings.Contains(string(changedResult), `"rules_match":false`) {
		t.Fatal("modified in-memory rules claimed original configuration")
	}
	payload["managed_rules_changed"] = false
	payload["rules_sha256"] = strings.Repeat("0", 64)
	raw, _ := json.Marshal(payload)
	result, err := verifyInspection(raw, doc)
	if err != nil || !strings.Contains(string(result), `"rules_match":false`) {
		t.Fatal("same revision with changed bytes accepted")
	}
}
func TestInspectionRejectsIncompleteAndOversizeResults(t *testing.T) {
	for _, raw := range []string{`null`, `[]`, `{}`, `{"read_only":false,"revision":0,"rules_sha256":""}`, strings.Repeat("x", 96*1024+1)} {
		if _, err := verifyInspection(json.RawMessage(raw), EmptyRules()); err == nil {
			t.Fatal("accepted invalid inspection")
		}
	}
}

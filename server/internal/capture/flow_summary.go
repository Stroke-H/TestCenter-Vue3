package capture

import (
	"encoding/json"
	"fmt"
	"unicode/utf8"
)

const MaxFlowSummaryBytes = 8 * 1024

// List fields are a closed projection. Future protocol extensions, comments,
// headers and bodies remain in detail/native archives, never in every page.
type flowListSummary struct {
	ID             string   `json:"id"`
	Kind           FlowKind `json:"kind"`
	NativeType     string   `json:"native_type,omitempty"`
	Method         string   `json:"method,omitempty"`
	URL            string   `json:"url"`
	ResponseStatus *int     `json:"response_status,omitempty"`
	HasWebSocket   bool     `json:"has_websocket"`
	MessageCount   *int     `json:"message_count,omitempty"`
	Error          string   `json:"error,omitempty"`
	StartedAt      *float64 `json:"started_at,omitempty"`
	URLTruncated   bool     `json:"url_truncated,omitempty"`
	ErrorTruncated bool     `json:"error_truncated,omitempty"`
}

func boundedListText(value string, limit int) (string, bool) {
	if len(value) <= limit {
		return value, false
	}
	value = value[:limit]
	for !utf8.ValidString(value) {
		value = value[:len(value)-1]
	}
	return value + "…", true
}
func projectFlowSummary(raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) > MaxEventBytes {
		return nil, ErrQuota
	}
	var value flowListSummary
	if json.Unmarshal(raw, &value) != nil || value.ID == "" || len(value.ID) > 128 {
		return nil, fmt.Errorf("invalid flow summary")
	}
	switch value.Kind {
	case HTTPFlow, TCPFlow, UDPFlow, DNSFlow, UnknownFlow:
	default:
		return nil, fmt.Errorf("invalid flow kind")
	}
	value.Method, _ = boundedListText(value.Method, 32)
	value.NativeType, _ = boundedListText(value.NativeType, 64)
	text, truncated := boundedListText(value.URL, 2048)
	value.URL = text
	value.URLTruncated = value.URLTruncated || truncated
	text, truncated = boundedListText(value.Error, 512)
	value.Error = text
	value.ErrorTruncated = value.ErrorTruncated || truncated
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	if len(encoded) > MaxFlowSummaryBytes {
		text, truncated = boundedListText(value.URL, 512)
		value.URL = text
		value.URLTruncated = value.URLTruncated || truncated
		text, truncated = boundedListText(value.Error, 128)
		value.Error = text
		value.ErrorTruncated = value.ErrorTruncated || truncated
		encoded, err = json.Marshal(value)
	}
	if err != nil {
		return nil, err
	}
	if len(encoded) > MaxFlowSummaryBytes {
		return nil, ErrQuota
	}
	return encoded, nil
}

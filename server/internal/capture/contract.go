package capture

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

const MaxEventBytes = 256 * 1024

// Header fields are ordered pairs: map[string]string would lose repeated headers.
type Header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type FlowKind string

const (
	HTTPFlow FlowKind = "http"
	DNSFlow  FlowKind = "dns"
	TCPFlow  FlowKind = "tcp"
	UDPFlow  FlowKind = "udp"
	// WebSocket belongs to its HTTP handshake flow, with separate messages.
	UnknownFlow FlowKind = "unknown"
)

type BodyState string

const (
	BodyComplete    BodyState = "complete"
	BodyStreamed    BodyState = "streamed"
	BodyNotRecorded BodyState = "not_recorded"
	BodyUnavailable BodyState = "unavailable"
)

// BodyRef never carries a filesystem path or inlined body. Preview truncation
// must not be confused with missing raw bytes or a truncated native archive.
type BodyRef struct {
	ArtifactID       string    `json:"artifact_id,omitempty"`
	State            BodyState `json:"state"`
	RawBytes         int64     `json:"raw_bytes"`
	RecordedBytes    int64     `json:"recorded_bytes"`
	PreviewTruncated bool      `json:"preview_truncated"`
	SHA256           string    `json:"sha256,omitempty"`
}

type FlowSummary struct {
	ID             string   `json:"id"`
	Kind           FlowKind `json:"kind"`
	NativeType     string   `json:"native_type"`
	Method         string   `json:"method,omitempty"`
	URL            string   `json:"url,omitempty"`
	ResponseStatus *int     `json:"response_status,omitempty"`
	RequestHeaders []Header `json:"request_headers,omitempty"`
	Body           *BodyRef `json:"body,omitempty"`
	HasWebSocket   bool     `json:"has_websocket"`
	// Future protocol metadata is retained, not flattened into HTTP or discarded.
	Extensions json.RawMessage `json:"extensions,omitempty"`
}

// Event is an envelope for an authenticated, bounded worker bridge. Payload
// semantics and durable acknowledgement belong to the receiver, not this type.
type Event struct {
	Version   int             `json:"version"`
	SessionID string          `json:"session_id"`
	Sequence  uint64          `json:"sequence"`
	Kind      string          `json:"kind"`
	FlowID    string          `json:"flow_id,omitempty"`
	Payload   json.RawMessage `json:"payload"`
}

func DecodeEvent(data []byte) (Event, error) {
	if len(data) > MaxEventBytes {
		return Event{}, fmt.Errorf("capture event exceeds %d bytes; bodies must use artifact storage", MaxEventBytes)
	}
	var event Event
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&event); err != nil {
		return Event{}, fmt.Errorf("invalid capture event: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return Event{}, fmt.Errorf("capture event must contain exactly one JSON object")
	}
	if event.Version != ContractVersion || !validSessionID(event.SessionID) || event.Sequence == 0 {
		return Event{}, fmt.Errorf("invalid capture event version, session or sequence")
	}
	switch event.Kind {
	case "flow.upsert", "flow.remove", "message.append":
		if event.FlowID == "" || len(event.FlowID) > 128 {
			return Event{}, fmt.Errorf("capture flow event requires a bounded flow ID")
		}
	case "worker.state", "worker.gap", "worker.command":
	default:
		return Event{}, fmt.Errorf("unsupported capture event kind")
	}
	trimmed := bytes.TrimSpace(event.Payload)
	if len(trimmed) < 2 || trimmed[0] != '{' || !json.Valid(trimmed) {
		return Event{}, fmt.Errorf("capture payload must be a JSON object")
	}
	return event, nil
}

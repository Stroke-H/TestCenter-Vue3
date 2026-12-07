package capture

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestEventRetainsOpaqueProtocolPayload(t *testing.T) {
	input := `{"version":1,"session_id":"b4360b9d-d37d-4cdf-86dd-a0944b5b6349","sequence":1,"kind":"flow.upsert","flow_id":"native-flow","payload":{"kind":"unknown","native_type":"future-protocol","extensions":{"binary_ref":"object-1"}}}`
	event, err := DecodeEvent([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	var flow FlowSummary
	if err := json.Unmarshal(event.Payload, &flow); err != nil {
		t.Fatal(err)
	}
	if flow.Kind != UnknownFlow || !strings.Contains(string(flow.Extensions), "object-1") {
		t.Fatal("lost future protocol")
	}
}

func TestEventRejectsInvalidEnvelopes(t *testing.T) {
	base := Event{Version: 1, SessionID: baselineConfig().SessionID, Sequence: 1, Kind: "flow.upsert", FlowID: "f1", Payload: json.RawMessage(`{}`)}
	cases := map[string]func(*Event){
		"version":       func(e *Event) { e.Version = 2 },
		"session":       func(e *Event) { e.SessionID = "../other" },
		"zero sequence": func(e *Event) { e.Sequence = 0 },
		"unknown kind":  func(e *Event) { e.Kind = "run.shell" },
		"missing flow":  func(e *Event) { e.FlowID = "" },
		"huge flow ID":  func(e *Event) { e.FlowID = strings.Repeat("f", 129) },
		"array payload": func(e *Event) { e.Payload = json.RawMessage(`[]`) },
		"null payload":  func(e *Event) { e.Payload = json.RawMessage(`null`) },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			e := base
			mutate(&e)
			raw, err := json.Marshal(e)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := DecodeEvent(raw); err == nil {
				t.Fatal("accepted invalid event")
			}
		})
	}
	raw, _ := json.Marshal(base)
	for _, invalid := range [][]byte{append(raw, []byte(`{}`)...), []byte(`{"version":`), []byte(strings.Repeat(" ", MaxEventBytes+1)), append(raw[:len(raw)-1], []byte(`,"unexpected":true}`)...)} {
		if _, err := DecodeEvent(invalid); err == nil {
			t.Fatal("accepted malformed/unbounded event")
		}
	}
}

func TestFlowSummaryPreservesRepeatedHeadersAndBodyCompleteness(t *testing.T) {
	flow := FlowSummary{Kind: HTTPFlow, RequestHeaders: []Header{{"x-test", "first"}, {"x-test", "second"}}, Body: &BodyRef{State: BodyStreamed, RawBytes: 100, RecordedBytes: 0, PreviewTruncated: false}}
	raw, err := json.Marshal(flow)
	if err != nil {
		t.Fatal(err)
	}
	var got FlowSummary
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.RequestHeaders) != 2 || got.RequestHeaders[1].Value != "second" || got.Body.State != BodyStreamed || got.Body.PreviewTruncated {
		t.Fatal("lossy flow contract")
	}
}

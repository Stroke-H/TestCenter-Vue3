package capture

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestRuleValidationRejectsUnsafeContracts(t *testing.T) {
	valid := EmptyRules()
	valid.Rules = []Rule{{ID: "fixture", Kind: "header", Enabled: true, Phase: "request", Dialect: "mitmproxy", Filter: "~http", Name: "X-Fixture", Value: "value"}}
	if err := ValidateRules(valid); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*RuleDocument){
		"unknown kind":       func(d *RuleDocument) { d.Rules[0].Kind = "shell" },
		"unknown dialect":    func(d *RuleDocument) { d.Rules[0].Dialect = "proxy-pin-regex" },
		"header injection":   func(d *RuleDocument) { d.Rules[0].Value = "value\r\nInjected: yes" },
		"framing header":     func(d *RuleDocument) { d.Rules[0].Name = "Content-Length" },
		"unknown variable":   func(d *RuleDocument) { d.Rules[0].Value = "{{missing}}" },
		"invalid phase":      func(d *RuleDocument) { d.Rules[0].Phase = "socket" },
		"unsafe destination": func(d *RuleDocument) { d.Rules[0].Kind = "map_remote"; d.Rules[0].Value = "file:///etc/passwd" },
		"unbounded timeout": func(d *RuleDocument) {
			d.Rules[0].Kind = "breakpoint"
			d.Rules[0].Timeout = 1000
			d.Rules[0].TimeoutAction = "resume"
		},
		"large value": func(d *RuleDocument) { d.Rules[0].Value = strings.Repeat("x", 32769) },
	} {
		t.Run(name, func(t *testing.T) {
			doc := EmptyRules()
			doc.Rules = append([]Rule{}, valid.Rules...)
			change(&doc)
			if ValidateRules(doc) == nil {
				t.Fatal("invalid rule accepted")
			}
		})
	}
}
func TestControlQueueIdempotentResolution(t *testing.T) {
	worker := &Worker{done: make(chan struct{})}
	worker.control.pending = map[string]*commandSlot{}
	runtime := &Runtime{workers: map[string]*Worker{"fixture": worker}}
	done := make(chan error, 1)
	go func() {
		_, err := runtime.Control(context.Background(), "fixture", "request.replay", map[string]string{"flow_id": "native"})
		done <- err
	}()
	deadline := time.Now().Add(time.Second)
	var commands []ControlCommand
	for time.Now().Before(deadline) {
		commands = worker.control.commands()
		if len(commands) > 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if len(commands) != 1 {
		t.Fatal("command not queued")
	}
	if worker.control.commands()[0].ID != commands[0].ID {
		t.Fatal("unacknowledged command identity changed")
	}
	worker.control.resolve(ControlResult{ID: commands[0].ID, OK: true, Data: json.RawMessage(`{"flow_id":"new"}`)})
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("result not delivered")
	}
	if len(worker.control.commands()) != 0 {
		t.Fatal("completed command still queued")
	}
	if _, err := runtime.Control(context.Background(), "fixture", "shell.exec", map[string]string{}); err == nil {
		t.Fatal("arbitrary command accepted")
	}
}

func TestHTTPDelayHasPerRuleAndDocumentBudget(t *testing.T) {
	doc := EmptyRules()
	rule := Rule{ID: "delay", Kind: "delay", Enabled: true, Phase: "response", Dialect: "mitmproxy", Filter: "~http", Timeout: 1}
	doc.Rules = []Rule{rule}
	if err := ValidateRules(doc); err != nil {
		t.Fatal(err)
	}
	for _, seconds := range []int{0, -1, 11, 999999} {
		doc.Rules[0].Timeout = seconds
		if ValidateRules(doc) == nil {
			t.Fatal("unbounded delay accepted")
		}
	}
	doc.Rules = nil
	for _, id := range []string{"one", "two", "three", "four"} {
		copy := rule
		copy.ID = id
		copy.Timeout = 10
		doc.Rules = append(doc.Rules, copy)
	}
	if ValidateRules(doc) == nil {
		t.Fatal("aggregate delay budget ignored")
	}
	doc.Rules[3].Enabled = false
	if err := ValidateRules(doc); err != nil {
		t.Fatal("disabled delay should not consume active budget", err)
	}
}

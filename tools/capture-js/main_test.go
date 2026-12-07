package main

import (
	"encoding/json"
	"testing"
)

func TestCallbacksAndClosedWorld(t *testing.T) {
	input := Input{Phase: "request", Script: `async function onRequest(c,r){r.headers["X-Env"]=c.env.kind;return r}`, Request: map[string]any{"url": "https://example.test", "method": "GET", "headers": map[string]string{}}, Env: map[string]string{"kind": "fixture"}}
	raw, err := evaluate(input)
	if err != nil || !json.Valid(raw) {
		t.Fatal(err)
	}
	for _, script := range []string{`function onRequest(c,r){return fetch("http://example.test")}`, `function onRequest(){return require("fs")}`, `function onRequest(){while(true){}}`, `function onRequest(){return new Promise(function(){})}`, `function onRequest(){return "x".repeat(200000)}`} {
		input.Script = script
		if _, err = evaluate(input); err == nil {
			t.Fatal("unsupported script accepted")
		}
	}
}

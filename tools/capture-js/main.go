// Runs only inside a bounded, network-none scratch container in production.
package main

import (
	"encoding/json"
	"fmt"
	"github.com/dop251/goja"
	"io"
	"os"
	"time"
)

type Input struct {
	Phase    string            `json:"phase"`
	Script   string            `json:"script"`
	Request  map[string]any    `json:"request"`
	Response map[string]any    `json:"response"`
	Env      map[string]string `json:"env"`
}

func evaluate(input Input) (json.RawMessage, error) {
	if (input.Phase != "request" && input.Phase != "response") || len(input.Script) > 32768 || input.Request == nil {
		return nil, fmt.Errorf("invalid_input")
	}
	vm := goja.New()
	vm.SetMaxCallStackSize(256)
	timer := time.AfterFunc(150*time.Millisecond, func() { vm.Interrupt("deadline") })
	defer timer.Stop()
	// JSON data and ECMAScript builtins only; no require/Node, Go callbacks, network, file or secret adapters.
	data, _ := json.Marshal(input)
	vm.Set("__capture_input", string(data))
	if _, err := vm.RunString(`var __capture_data=JSON.parse(__capture_input);var request=__capture_data.request,response=__capture_data.response,context={env:__capture_data.env||{}};delete __capture_input;delete __capture_data;`); err != nil {
		return nil, err
	}
	if _, err := vm.RunString(`"use strict";var console=Object.freeze({log:function(){},warn:function(){},error:function(){},info:function(){}});Object.freeze(context.env);Object.freeze(context);`); err != nil {
		return nil, err
	}
	if _, err := vm.RunString(input.Script); err != nil {
		return nil, err
	}
	name := "onRequest"
	if input.Phase == "response" {
		name = "onResponse"
	}
	fn, ok := goja.AssertFunction(vm.Get(name))
	if !ok {
		return nil, fmt.Errorf("missing_callback")
	}
	args := []goja.Value{vm.Get("context"), vm.Get("request")}
	if input.Phase == "response" {
		args = append(args, vm.Get("response"))
	}
	value, err := fn(goja.Undefined(), args...)
	if err != nil {
		return nil, err
	}
	if promise, ok := value.Export().(*goja.Promise); ok {
		if promise.State() != goja.PromiseStateFulfilled {
			return nil, fmt.Errorf("unresolved_or_rejected_promise")
		}
		value = promise.Result()
	}
	vm.Set("__capture_result", value)
	result, err := vm.RunString(`JSON.stringify(__capture_result)`)
	if err != nil {
		return nil, err
	}
	if goja.IsUndefined(result) {
		return nil, fmt.Errorf("undefined_output")
	}
	raw := []byte(result.String())
	if len(raw) > 131072 || !json.Valid(raw) {
		return nil, fmt.Errorf("output_limit")
	}
	return json.RawMessage(raw), nil
}
func main() {
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, 196609))
	if err != nil || len(raw) > 196608 {
		os.Exit(1)
	}
	var input Input
	if json.Unmarshal(raw, &input) != nil {
		os.Exit(1)
	}
	result, err := evaluate(input)
	if err != nil {
		json.NewEncoder(os.Stdout).Encode(map[string]string{"error": "script_failed_or_unsupported"})
		return
	}
	json.NewEncoder(os.Stdout).Encode(map[string]any{"message": result})
}

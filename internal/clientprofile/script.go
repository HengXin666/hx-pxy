package clientprofile

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/dop251/goja"
)

// ScriptTimeout bounds one script layer (CLIENT_API §3.2).
const ScriptTimeout = 2 * time.Second

const maxScriptBytes = 1 << 20

// RunScript runs a Verge script layer, `function main(config, profileName)`,
// and returns the configuration it returns. The configuration crosses into
// the JavaScript runtime as JSON so numbers, nested maps and lists come back
// in one predictable shape. goja is a pure Go interpreter: no CGO, no extra
// process, and Interrupt gives the hard timeout.
func RunScript(ctx context.Context, source string, config map[string]any, profileName string) (map[string]any, error) {
	if len(source) > maxScriptBytes {
		return nil, fmt.Errorf("script exceeds %d bytes", maxScriptBytes)
	}
	encoded, err := json.Marshal(config)
	if err != nil {
		return nil, fmt.Errorf("encode configuration for script: %w", err)
	}
	runtime := goja.New()
	runtime.SetFieldNameMapper(goja.TagFieldNameMapper("json", true))
	// Verge scripts commonly log; the logs have nowhere to go here.
	console := runtime.NewObject()
	noop := func(goja.FunctionCall) goja.Value { return goja.Undefined() }
	for _, name := range []string{"log", "info", "warn", "error", "debug"} {
		_ = console.Set(name, noop)
	}
	_ = runtime.Set("console", console)

	ctx, cancel := context.WithTimeout(ctx, ScriptTimeout)
	defer cancel()
	stopped := make(chan struct{})
	defer close(stopped)
	go func() {
		select {
		case <-ctx.Done():
			runtime.Interrupt(ctx.Err())
		case <-stopped:
		}
	}()

	if _, err := runtime.RunString(source); err != nil {
		return nil, scriptError(err)
	}
	main, ok := goja.AssertFunction(runtime.Get("main"))
	if !ok {
		return nil, errors.New("script must define function main(config, profileName)")
	}
	parse, _ := goja.AssertFunction(runtime.Get("JSON").ToObject(runtime).Get("parse"))
	stringify, _ := goja.AssertFunction(runtime.Get("JSON").ToObject(runtime).Get("stringify"))
	argument, err := parse(goja.Undefined(), runtime.ToValue(string(encoded)))
	if err != nil {
		return nil, scriptError(err)
	}
	result, err := main(goja.Undefined(), argument, runtime.ToValue(profileName))
	if err != nil {
		return nil, scriptError(err)
	}
	if goja.IsUndefined(result) || goja.IsNull(result) {
		return nil, errors.New("script main returned no configuration")
	}
	output, err := stringify(goja.Undefined(), result)
	if err != nil {
		return nil, scriptError(err)
	}
	decoder := json.NewDecoder(bytes.NewReader([]byte(output.String())))
	decoder.UseNumber()
	var decoded any
	if err := decoder.Decode(&decoded); err != nil {
		return nil, fmt.Errorf("decode script result: %w", err)
	}
	converted, ok := fromJSON(decoded).(map[string]any)
	if !ok {
		return nil, errors.New("script main must return an object")
	}
	return converted, nil
}

func scriptError(err error) error {
	var interrupted *goja.InterruptedError
	if errors.As(err, &interrupted) {
		return fmt.Errorf("script exceeded %s", ScriptTimeout)
	}
	return fmt.Errorf("script failed: %w", err)
}

// fromJSON turns json.Number into int when it is integral so the YAML the
// compiler writes keeps `port: 443`, not `port: 443.0`.
func fromJSON(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		for key, item := range typed {
			typed[key] = fromJSON(item)
		}
		return typed
	case []any:
		for index, item := range typed {
			typed[index] = fromJSON(item)
		}
		return typed
	case json.Number:
		if integer, err := typed.Int64(); err == nil {
			return int(integer)
		}
		if float, err := typed.Float64(); err == nil && !math.IsInf(float, 0) {
			return float
		}
		return typed.String()
	default:
		return value
	}
}

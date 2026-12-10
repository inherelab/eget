package cli

import (
	"bytes"
	"testing"

	"github.com/gookit/goutil/x/assert"
)

// TestApp_ServeAliasRoutesToWebCommand covers both the gcli alias and the app
// flag pre-validation: without the commandAliases entry, "serve --port" would be
// rejected as an undefined option before gcli ever sees it.
func TestApp_ServeAliasRoutesToWebCommand(t *testing.T) {
	for _, name := range []string{"web", "serve"} {
		t.Run(name, func(t *testing.T) {
			calls := make([]commandCall, 0, 1)
			handler := func(cmdName string, options any) error {
				calls = append(calls, commandCall{name: cmdName, options: options})
				return nil
			}

			var stdout bytes.Buffer
			var stderr bytes.Buffer
			err := newApp(handler, &stdout, &stderr).RunWithArgs([]string{name, "--port", "9123"})

			assert.NoErr(t, err)
			if len(calls) != 1 {
				t.Fatalf("expected one handler call, got %d", len(calls))
			}
			assert.Eq(t, "web", calls[0].name)

			opts, ok := calls[0].options.(*WebOptions)
			if !ok {
				t.Fatalf("expected WebOptions, got %T", calls[0].options)
			}
			assert.Eq(t, 9123, opts.Port)
		})
	}
}

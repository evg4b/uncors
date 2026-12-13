package script_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/evg4b/uncors/internal/config"
	"github.com/evg4b/uncors/internal/handler/script"
	"github.com/evg4b/uncors/internal/server"
	"github.com/spf13/afero"
)

const benchJSONScript = `
local json = require("json")
local input = json.decode(request.body)
response.headers["Content-Type"] = "application/json"
response:WriteHeader(200)
response:WriteString(json.encode({result = input.a + input.b, path = request.path}))
`

func benchmarkScript(b *testing.B, source config.ScriptSource, body string) {
	b.Helper()

	fs := afero.NewMemMapFs()

	err := afero.WriteFile(fs, "/script.lua", []byte(benchJSONScript), 0o600)
	if err != nil {
		b.Fatal(err)
	}

	handler := script.NewHandler(
		script.WithScript(&config.Script{Script: source}),
		script.WithFileSystem(fs),
	)

	b.ReportAllocs()

	for b.Loop() {
		request := httptest.NewRequestWithContext(b.Context(), http.MethodPost, "/api/sum", strings.NewReader(body))
		recorder := server.NewResponseRecorder(httptest.NewRecorder())

		err = handler.ServeHTTP(recorder, request)
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkScriptInline(b *testing.B) {
	benchmarkScript(b, config.InlineScript(`response:WriteString("ok")`), "")
}

func BenchmarkScriptInlineJSON(b *testing.B) {
	benchmarkScript(b, config.InlineScript(benchJSONScript), `{"a": 1, "b": 2}`)
}

func BenchmarkScriptFileJSON(b *testing.B) {
	benchmarkScript(b, config.ScriptFile("/script.lua"), `{"a": 1, "b": 2}`)
}

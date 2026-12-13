package script_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/evg4b/uncors/internal/config"
	"github.com/evg4b/uncors/internal/handler/script"
	"github.com/evg4b/uncors/internal/server"
	"github.com/evg4b/uncors/internal/urlreplacer"
	"github.com/evg4b/uncors/testing/hosts"
	"github.com/evg4b/uncors/testing/mocks"
	"github.com/spf13/afero"
)

const benchMappings = 10

const benchURL = "http://localhost:3000/api/sum"

const benchJSONScript = `
local json = require("json")
local input = json.decode(request.body)
response.headers["Content-Type"] = "application/json"
response:WriteHeader(200)
response:WriteString(json.encode({result = input.a + input.b, path = request.path}))
`

func benchmarkScript(b *testing.B, source config.ScriptSource, body string) {
	b.Helper()

	benchmarkScriptWith(b, source, body, mocks.NewReplacerFactoryMock(b))
}

func benchmarkScriptWith(
	b *testing.B,
	source config.ScriptSource,
	body string,
	replacers urlreplacer.ReplacerFactory,
) {
	b.Helper()

	fs := afero.NewMemMapFs()

	err := afero.WriteFile(fs, "/script.lua", []byte(benchJSONScript), 0o600)
	if err != nil {
		b.Fatal(err)
	}

	handler := script.NewHandler(
		script.WithScript(&config.Script{Script: source}),
		script.WithFileSystem(fs),
		script.WithURLReplacerFactory(replacers),
	)

	b.ReportAllocs()

	for b.Loop() {
		request := httptest.NewRequestWithContext(b.Context(), http.MethodPost, benchURL, strings.NewReader(body))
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

const benchReplaceURLScript = `
local json = require("json")
local links = {}
for i = 1, 10 do
  links[i] = request:ReplaceURL("https://api.example.com/users/" .. i .. "?expand=true")
end
response.headers["Content-Type"] = "application/json"
response:WriteString(json.encode(links))
`

func BenchmarkScriptReplaceURL(b *testing.B) {
	mappings := make(config.Mappings, 0, benchMappings)
	for i := range benchMappings - 1 {
		mappings = append(mappings, config.Mapping{
			From: hosts.Parse(fmt.Sprintf("http://other%d.local:3000", i)),
			To:   hosts.Parse(fmt.Sprintf("https://other%d.example.com", i)),
		})
	}

	mappings = append(mappings, config.Mapping{
		From: hosts.Parse("http://localhost:3000"),
		To:   hosts.Parse("https://api.example.com"),
	})

	replacers, err := urlreplacer.NewURLReplacerFactory(mappings)
	if err != nil {
		b.Fatal(err)
	}

	benchmarkScriptWith(b, config.InlineScript(benchReplaceURLScript), "", replacers)
}

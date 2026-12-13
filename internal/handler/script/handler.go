package script

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/evg4b/uncors/internal/events"
	"github.com/evg4b/uncors/internal/tracking"

	"github.com/spf13/afero"
	lua "github.com/yuin/gopher-lua"
	"github.com/yuin/gopher-lua/parse"

	"github.com/evg4b/uncors/internal/config"
	"github.com/evg4b/uncors/internal/contracts"
	"github.com/evg4b/uncors/internal/helpers"
	"github.com/evg4b/uncors/internal/infra"
	"github.com/evg4b/uncors/internal/telemetry"
	"github.com/evg4b/uncors/internal/urlreplacer"
	"go.opentelemetry.io/otel/attribute"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	"go.opentelemetry.io/otel/trace"
)

const (
	DefaultTimeout = 30 * time.Second
	chunkName      = "<string>"
)

type Handler struct {
	script    *config.Script
	fs        afero.Fs
	replacers urlreplacer.ReplacerFactory
	compiled  atomic.Pointer[compiledScript]
}

type compiledScript struct {
	source string
	proto  *lua.FunctionProto
}

func NewHandler(options ...HandlerOption) *Handler {
	handler := helpers.ApplyOptions(&Handler{}, options)

	helpers.AssertIsDefined(handler.script, "ScriptHandler: Script is not configured")
	helpers.AssertIsDefined(handler.fs, "ScriptHandler: File system is not configured")
	helpers.AssertIsDefined(handler.replacers, "ScriptHandler: URL replacer factory is not configured")

	return handler
}

func (h *Handler) ServeHTTP(writer contracts.ResponseWriter, request *contracts.Request) error {
	request, span := telemetry.StartRequest(request, "script.serve")
	defer span.End()

	tracking.Claim(request.Context(), events.HandlerScript)

	var startedAt time.Time

	if telemetry.Enabled() {
		startedAt = time.Now()
	}

	if span.IsRecording() {
		span.SetAttributes(h.attributes()...)
	}

	err := h.executeScript(writer, request)

	if telemetry.Enabled() {
		duration := time.Since(startedAt)
		status := helpers.NormaliseStatusCode(writer.StatusCode())

		if span.IsRecording() {
			span.SetAttributes(semconv.HTTPResponseStatusCode(status))
		}

		telemetry.ScriptExecuted(request.Context(), duration, err)

		if err == nil {
			telemetry.Debug(request.Context(), "script executed",
				h.source(), slog.Int("status", status), slog.Duration("duration", duration))
		}
	}

	if err != nil {
		telemetry.Fail(span, err)

		return err
	}

	return nil
}

func (h *Handler) source() slog.Attr {
	return slog.String("script", h.script.Script.String())
}

func (h *Handler) attributes() []attribute.KeyValue {
	return []attribute.KeyValue{attribute.String("uncors.script.source", h.script.Script.String())}
}

func (h *Handler) executeScript(writer contracts.ResponseWriter, request *contracts.Request) error {
	luaState := newLuaState()
	defer luaState.Close()

	reqTable, err := createRequestTable(luaState, request, h.maxBodySize())
	if err != nil {
		return err
	}

	addReplaceURLMethod(luaState, reqTable, h.replacers, request)

	corsWriter := infra.NewCorsWriter(writer, request)

	respTable := createResponseTable(luaState, corsWriter)

	luaState.SetGlobal("request", reqTable)
	luaState.SetGlobal("response", respTable)

	ctx, cancel := context.WithTimeoutCause(request.Context(), h.timeout(), ErrScriptTimeout)
	defer cancel()

	luaState.SetContext(ctx)

	err = h.runScript(ctx, luaState)
	if err != nil {
		cause := context.Cause(ctx)
		if cause != nil {
			return fmt.Errorf("script error: %w: %w", cause, err)
		}

		return fmt.Errorf("script error: %w", err)
	}

	corsWriter.ExposeHeaders()

	return nil
}

func (h *Handler) timeout() time.Duration {
	if h.script.Config.Timeout > 0 {
		return h.script.Config.Timeout
	}

	return DefaultTimeout
}

func (h *Handler) maxBodySize() int64 {
	if h.script.Config.MaxBodySize > 0 {
		return h.script.Config.MaxBodySize
	}

	return DefaultMaxBodySize
}

func (h *Handler) runScript(ctx context.Context, luaState *lua.LState) error {
	function, err := h.compile(ctx, luaState)
	if err != nil {
		return err
	}

	_, span := telemetry.Start(ctx, "script.lua.execute")
	defer span.End()

	luaState.Push(function)

	err = luaState.PCall(0, lua.MultRet, nil)
	if err != nil && telemetry.Enabled() {
		h.recordStackTrace(ctx, span, err)
	}

	telemetry.Fail(span, err)

	return err
}

// recordStackTrace keeps the Lua stack trace, which the error returned to the
// server does not carry.
func (h *Handler) recordStackTrace(ctx context.Context, span trace.Span, err error) {
	var apiErr *lua.ApiError
	if !errors.As(err, &apiErr) || apiErr.StackTrace == "" {
		return
	}

	if span.IsRecording() {
		span.SetAttributes(attribute.String("uncors.script.stack_trace", apiErr.StackTrace))
	}

	telemetry.Warn(ctx, "lua script failed",
		h.source(), telemetry.Err(err), slog.String("stack_trace", apiErr.StackTrace))
}

func (h *Handler) compile(ctx context.Context, luaState *lua.LState) (*lua.LFunction, error) {
	_, span := telemetry.Start(ctx, "script.lua.compile")
	defer span.End()

	source, err := h.script.Script.Load(h.fs)
	if err != nil {
		err = fmt.Errorf("%w: %s", ErrScriptFileNotFound, err.Error())
		telemetry.Fail(span, err)

		return nil, err
	}

	if span.IsRecording() {
		span.SetAttributes(attribute.Int("uncors.script.bytes", len(source)))
	}

	proto, err := h.proto(source)
	if err != nil {
		telemetry.Fail(span, err)

		return nil, err
	}

	return luaState.NewFunctionFromProto(proto), nil
}

func (h *Handler) proto(source string) (*lua.FunctionProto, error) {
	if cached := h.compiled.Load(); cached != nil && cached.source == source {
		return cached.proto, nil
	}

	chunk, err := parse.Parse(strings.NewReader(source), chunkName)
	if err != nil {
		return nil, err
	}

	proto, err := lua.Compile(chunk, chunkName)
	if err != nil {
		return nil, err
	}

	h.compiled.Store(&compiledScript{source: source, proto: proto})

	return proto, nil
}

type HandlerOption = func(*Handler)

func WithScript(script *config.Script) HandlerOption {
	return func(h *Handler) {
		h.script = script
	}
}

func WithURLReplacerFactory(replacers urlreplacer.ReplacerFactory) HandlerOption {
	return func(h *Handler) {
		h.replacers = replacers
	}
}

func WithFileSystem(fs afero.Fs) HandlerOption {
	return func(h *Handler) {
		h.fs = fs
	}
}

package script

import (
	"context"
	"fmt"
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
	"github.com/evg4b/uncors/internal/infra"
)

const (
	DefaultTimeout = 30 * time.Second
	chunkName      = "<string>"
)

type Handler struct {
	script   *config.Script
	fs       afero.Fs
	compiled atomic.Pointer[compiledScript]
}

type compiledScript struct {
	source string
	proto  *lua.FunctionProto
}

func NewHandler(script *config.Script, fs afero.Fs) *Handler {
	return &Handler{
		script: script,
		fs:     fs,
	}
}

func (h *Handler) ServeHTTP(writer contracts.ResponseWriter, request *contracts.Request) error {
	tracking.Claim(request.Context(), events.HandlerScript)

	return h.executeScript(writer, request)
}

func (h *Handler) executeScript(writer contracts.ResponseWriter, request *contracts.Request) error {
	luaState := newLuaState()
	defer luaState.Close()

	reqTable, err := createRequestTable(luaState, request, h.maxBodySize())
	if err != nil {
		return err
	}

	addReplaceURLMethod(luaState, reqTable, request)

	corsWriter := infra.NewCORSWriter(writer, request)

	respTable := createResponseTable(luaState, corsWriter)

	luaState.SetGlobal("request", reqTable)
	luaState.SetGlobal("response", respTable)

	ctx, cancel := context.WithTimeoutCause(request.Context(), h.timeout(), ErrScriptTimeout)
	defer cancel()

	luaState.SetContext(ctx)

	err = h.runScript(luaState)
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

func (h *Handler) runScript(luaState *lua.LState) error {
	function, err := h.compile(luaState)
	if err != nil {
		return err
	}

	luaState.Push(function)

	return luaState.PCall(0, lua.MultRet, nil)
}

func (h *Handler) compile(luaState *lua.LState) (*lua.LFunction, error) {
	source, err := h.script.Script.Load(h.fs)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrScriptFileNotFound, err.Error())
	}

	proto, err := h.proto(source)
	if err != nil {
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

	h.compiled.Store(&compiledScript{
		source: source,
		proto:  proto,
	})

	return proto, nil
}

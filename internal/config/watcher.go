package config

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/fsnotify/fsnotify"
)

const debounceDelay = 100 * time.Millisecond

var errAlreadyWatching = errors.New("watcher is already watching")

type Watcher struct {
	filePath   string
	fsWatcher  *fsnotify.Watcher
	isWatching atomic.Bool
}

func NewWatcher(filePath string) *Watcher {
	return &Watcher{
		filePath: filePath,
	}
}

func (w *Watcher) Watch(ctx context.Context, onChange func(), onError func(error)) error {
	if w.isWatching.Load() {
		return errAlreadyWatching
	}

	if w.filePath == "" {
		return nil
	}

	fsWatcher, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("failed to create file watcher: %w", err)
	}

	// Editors save by renaming a temp file over the target, which replaces its
	// inode: a watch on the file itself goes silent after the first save.
	dir := filepath.Dir(w.filePath)

	err = fsWatcher.Add(dir)
	if err != nil {
		return errors.Join(
			fsWatcher.Close(),
			fmt.Errorf("failed to watch config directory '%s': %w", dir, err),
		)
	}

	w.fsWatcher = fsWatcher
	w.isWatching.Store(true)

	go w.run(ctx, onChange, onError)

	return nil
}

func (w *Watcher) Close() error {
	if w.fsWatcher != nil {
		err := w.fsWatcher.Close()
		if err != nil {
			return fmt.Errorf("failed to close config watcher: %w", err)
		}
	}

	return nil
}

func (w *Watcher) run(ctx context.Context, onChange func(), onError func(error)) {
	var debounce *time.Timer

	defer func() {
		if debounce != nil {
			debounce.Stop()
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return

		case event, ok := <-w.fsWatcher.Events:
			if !ok {
				return
			}

			w.handleEvent(event, &debounce, onChange)

		case err, ok := <-w.fsWatcher.Errors:
			if !ok {
				return
			}

			if onError != nil {
				onError(err)
			}
		}
	}
}

func (w *Watcher) handleEvent(event fsnotify.Event, debounce **time.Timer, onChange func()) {
	if filepath.Base(event.Name) != filepath.Base(w.filePath) {
		return
	}

	if event.Has(fsnotify.Write) || event.Has(fsnotify.Create) || event.Has(fsnotify.Rename) {
		if *debounce != nil {
			(*debounce).Stop()
		}

		*debounce = time.AfterFunc(debounceDelay, onChange)
	}
}

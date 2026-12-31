package tui

import (
	"strings"
	"sync"
)

const (
	historyCapacity = 10_000
)

type history struct {
	mu    sync.RWMutex
	lines []string
	start int
}

func newHistory() *history {
	return &history{lines: make([]string, 0, historyCapacity)}
}

func (h *history) AppendLine(line string) int {
	h.mu.Lock()
	defer h.mu.Unlock()

	line = strings.TrimRight(line, "\n")
	newLines := strings.Split(line, "\n")
	evicted := 0

	for _, newLine := range newLines {
		if len(h.lines) < historyCapacity {
			h.lines = append(h.lines, newLine)

			continue
		}

		h.lines[h.start] = newLine
		h.start = (h.start + 1) % historyCapacity
		evicted++
	}

	return evicted
}

func (h *history) Window(from, to int) []string {
	h.mu.RLock()
	defer h.mu.RUnlock()

	from = max(from, 0)
	to = min(to, len(h.lines))

	if from >= to {
		return nil
	}

	window := make([]string, 0, to-from)
	for index := from; index < to; index++ {
		window = append(window, h.lines[(h.start+index)%len(h.lines)])
	}

	return window
}

func (h *history) LineCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()

	return len(h.lines)
}

func (h *history) Close() error {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.lines = nil
	h.start = 0

	return nil
}

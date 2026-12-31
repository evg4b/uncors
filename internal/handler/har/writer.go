package har

import (
	"fmt"

	"github.com/evg4b/uncors/internal/events"
	"github.com/evg4b/uncors/internal/helpers"
	harlib "github.com/evg4b/uncors/pkg/har"
	"github.com/spf13/afero"
)

type writerConfig struct {
	fs        afero.Fs
	publisher events.Publisher
	version   string
}

type WriterOption = func(*writerConfig)

func WithPublisher(publisher events.Publisher) WriterOption {
	return func(c *writerConfig) {
		c.publisher = publisher
	}
}

func WithVersion(version string) WriterOption {
	return func(c *writerConfig) {
		c.version = version
	}
}

func NewWriter(path string, fs afero.Fs, options ...WriterOption) *harlib.Writer {
	config := helpers.ApplyOptions(&writerConfig{
		fs:        fs,
		publisher: events.NoopPublisher{},
	}, options)

	creator := harlib.DefaultCreator
	if config.version != "" {
		creator.Version = config.version
	}

	reporter := &flushReporter{
		path:      path,
		publisher: config.publisher,
	}

	return harlib.NewWriter(path,
		harlib.WithFileSystem(config.fs),
		harlib.WithCreator(creator),
		harlib.WithFlushHandler(reporter.flushed),
	)
}

type flushReporter struct {
	path      string
	publisher events.Publisher

	// Set after a failed flush, so a failure streak produces one notice.
	failing bool
}

// Runs on the writer goroutine only, like every flush.
func (r *flushReporter) flushed(flush harlib.Flush) {
	if flush.Err != nil {
		r.reportFailure(flush.Err)

		return
	}

	r.failing = false
}

func (r *flushReporter) reportFailure(err error) {
	if r.failing {
		return
	}

	r.failing = true
	r.publisher.Publish(events.Notice{
		Level: events.NoticeError,
		Text:  fmt.Sprintf("HAR: cannot write %s: %v", r.path, err),
	})
}

package render

import (
	"github.com/evg4b/uncors/internal/events"
	"github.com/evg4b/uncors/internal/version"
)

type EventRenderer struct {
	output *CliOutput
}

func NewEventRenderer(output *CliOutput) *EventRenderer {
	return &EventRenderer{
		output: output,
	}
}

func (r *EventRenderer) Render(event events.Event) {
	switch typed := event.(type) {
	case events.RequestCompleted:
		r.output.Request(typed)
	case events.ServerStarted:
		PrintLogo(r.output, r.output.theme, version.Version)
		r.output.Print("")
		r.output.WarnBox(DisclaimerMessage)
		r.output.Print("")
		r.output.InfoBox(typed.Mappings.String())
		r.output.Print("")
	case events.ServerRestarted:
		r.output.InfoBox("Server restarted", typed.Mappings.String())
	case events.ServerStopped:
		r.output.Info("Server was stopped")
	case events.ReloadFailed:
		r.output.Errorf("Failed to reload configuration, keeping the previous one: %v", typed.Err)
	case events.NewVersionAvailable:
		r.output.Infof(NewVersionIsAvailable, typed.Current, typed.Latest)
		r.output.Print("")
	case events.Notice:
		r.renderNotice(typed)
	}
}

func (r *EventRenderer) renderNotice(notice events.Notice) {
	switch notice.Level {
	case events.NoticeWarning:
		r.output.Warn(notice.Text)
	case events.NoticeError:
		r.output.Error(notice.Text)
	case events.NoticeInfo:
		r.output.Info(notice.Text)
	}
}

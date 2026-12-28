package app

import (
	"context"
	"runtime"

	"github.com/geekterm/geekterm/internal/report"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// ReportService sends bug reports, only when the user asks for it.
type ReportService struct{ c *Core }

func NewReportService(c *Core) *ReportService { return &ReportService{c} }

// ReportState is what the window needs before anything is written.
type ReportState struct {
	Direct  bool   `json:"direct"` // without the browser and an account
	Version string `json:"version"`
	System  string `json:"system"`
}

func (s *ReportService) State() ReportState {
	name := map[string]string{"darwin": "macOS", "windows": "Windows", "linux": "Linux"}[runtime.GOOS]
	if name == "" {
		name = runtime.GOOS
	}
	return ReportState{report.Relay != "", Version, name + " (" + runtime.GOARCH + ")"}
}

func (s *ReportService) made(title, text string) report.Report {
	x := s.State()
	return report.Report{Title: title, Text: text, Version: x.Version, System: x.System}
}

// Send makes an issue, and returns its address.
func (s *ReportService) Send(ctx context.Context, title, text string) (string, error) {
	return report.Send(ctx, s.made(title, text))
}

// Browser opens the form on GitHub with the report in it.
func (s *ReportService) Browser(title, text string) error {
	u, err := report.Form(s.made(title, text))
	if err != nil {
		return err
	}
	return application.Get().Browser.OpenURL(u)
}

package provider

import (
	"context"
	"net/http"
	"strings"

	"github.com/miskith/mac-upgrader/internal/core"
	"github.com/miskith/mac-upgrader/internal/detect"
	"github.com/miskith/mac-upgrader/internal/selfupdate"
)

// SelfProvider checks GitHub Releases for newer versions of mac-upgrader itself
// and upgrades the binary via `<execPath> --self-update`.
type SelfProvider struct {
	updater        *selfupdate.Updater
	currentVersion string
	execPath       string
}

func NewSelfProvider(runner detect.Runner, client *http.Client, currentVersion, execPath string) *SelfProvider {
	return &SelfProvider{
		updater:        selfupdate.NewUpdater(client, runner),
		currentVersion: strings.TrimPrefix(strings.TrimSpace(currentVersion), "v"),
		execPath:       execPath,
	}
}

func (p *SelfProvider) ID() string              { return "mac-upgrader" }
func (p *SelfProvider) Name() string            { return "mac-upgrader (self)" }
func (p *SelfProvider) Category() core.Category { return core.CategorySystem }

func (p *SelfProvider) Detect(_ context.Context) core.Detection {
	ok, _ := p.updater.CanSelfUpdate(p.execPath, p.currentVersion)
	if !ok {
		return core.Detection{Available: false}
	}
	return core.Detection{
		Available:  true,
		BinaryPath: p.execPath,
		Version:    p.currentVersion,
	}
}

func (p *SelfProvider) CheckUpdates(ctx context.Context, _ core.CheckOptions) ([]core.Update, error) {
	if ok, _ := p.updater.CanSelfUpdate(p.execPath, p.currentVersion); !ok {
		return nil, nil
	}
	info, err := p.updater.Check(ctx, p.currentVersion)
	if err != nil {
		return nil, err
	}
	if !info.HasUpdate || selfupdate.ValidateRelease(info) != nil {
		return nil, nil
	}
	return []core.Update{{
		ProviderID:     p.ID(),
		ProviderName:   p.Name(),
		Name:           "mac-upgrader",
		CurrentVersion: info.CurrentVersion,
		LatestVersion:  info.LatestVersion,
		Bump:           info.Bump,
		Homepage:       "https://github.com/miskith/mac-upgrader",
		RepoURL:        "https://github.com/miskith/mac-upgrader",
	}}, nil
}

func (p *SelfProvider) UpgradeCommand(_ core.Update) []string {
	return []string{p.execPath, "--self-update"}
}

// Package app contains the application services used by the TUI. It
// coordinates configuration, inventory, the Git client, the scheduler, and the
// launchers without depending on the TUI.
package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"sync/atomic"

	"github.com/mmo-con/headquarters/internal/config"
	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/git"
	"github.com/mmo-con/headquarters/internal/inventory"
	"github.com/mmo-con/headquarters/internal/jobs"
	"github.com/mmo-con/headquarters/internal/launcher"
)

// Application bundles the services of one headquarters session.
type Application struct {
	ConfigPath string
	// ScanRoot, if set, replaces the configured inventory with discovery below
	// this directory, also after a reload.
	ScanRoot  string
	Config    *config.Config
	Git       *git.Client
	Scheduler *jobs.Scheduler
	GitClient *launcher.GitClient
	Launchers []launcher.Custom

	generation atomic.Uint64
}

// New creates the application services for a loaded configuration.
func New(configPath string, cfg *config.Config, client *git.Client) *Application {
	s := jobs.NewScheduler(limits(cfg))
	s.Detail = func(err error) (*int, string) { return git.ExitCode(err), git.Stderr(err) }
	return &Application{
		ConfigPath: configPath,
		Config:     cfg,
		Git:        client,
		Scheduler:  s,
		GitClient:  launcher.NewGitClient(cfg.GitClient, cfg.File),
		Launchers:  launcher.NewCustom(cfg.Launchers),
	}
}

// limits returns the parallelism per kind of job. The reads for the
// selected repository and the branch cleanup preview have a pool of their
// own with the limit of the inspections, so that they never wait for bulk
// inspections.
func limits(cfg *config.Config) map[jobs.Kind]int {
	return map[jobs.Kind]int{
		jobs.KindInspect: cfg.Git.InspectionParallelism,
		jobs.KindFetch:   cfg.Git.FetchParallelism,
		jobs.KindUpdate:  cfg.Git.FetchParallelism,
		jobs.KindDetail:  cfg.Git.InspectionParallelism,
	}
}

// SetScanRoot replaces the configured inventory with discovery below root.
// The replacement is applied again whenever the configuration is reloaded.
func (a *Application) SetScanRoot(root string) {
	a.ScanRoot = root
	a.Config.ScanOnly(root)
}

// LoadInventory resolves the inventory of the current configuration.
func (a *Application) LoadInventory(ctx context.Context) inventory.Result {
	return BuildInventory(ctx, a.Config, a.Git)
}

// BuildInventory resolves the inventory of cfg. It does not access the
// Application and may therefore run concurrently with the user interface.
func BuildInventory(ctx context.Context, cfg *config.Config, client *git.Client) inventory.Result {
	res := inventory.Build(ctx, cfg, client)
	res.Warnings = append(append([]string{}, cfg.Warnings...), res.Warnings...)
	return res
}

// Loaded is a configuration that has been read and checked but is not active
// yet.
type Loaded struct {
	Config *config.Config
	Git    *git.Client
}

// LoadConfig reads the configuration file again and checks its Git
// executable. It does not change the Application, so it may run concurrently
// with the user interface; Activate makes the result effective.
func (a *Application) LoadConfig(ctx context.Context) (*Loaded, error) {
	cfg, err := config.Load(a.ConfigPath, os.Getenv)
	if err != nil {
		return nil, err
	}
	if a.ScanRoot != "" {
		cfg.ScanOnly(a.ScanRoot)
	}
	client, _, err := git.Open(ctx, cfg.Git.Executable)
	if err != nil {
		return nil, err
	}
	return &Loaded{Config: cfg, Git: client}, nil
}

// Activate makes a loaded configuration effective: the Git executable,
// parallelism limits, the Git client, and launchers. It must be called from the
// goroutine that owns the Application, such as the Bubble Tea update loop.
func (a *Application) Activate(l *Loaded) {
	a.Config = l.Config
	a.Git = l.Git
	a.Scheduler.SetLimits(limits(l.Config))
	a.GitClient = launcher.NewGitClient(l.Config.GitClient, l.Config.File)
	a.Launchers = launcher.NewCustom(l.Config.Launchers)
}

// NextGeneration returns a new refresh generation.
func (a *Application) NextGeneration() uint64 { return a.generation.Add(1) }

// FetchOptions returns the configured fetch options.
func (a *Application) FetchOptions() git.FetchOptions {
	return git.FetchOptions{Prune: a.Config.Git.FetchPrune}
}

// InteractiveFetchCommand returns the fetch of r for the terminal handover,
// which may prompt for credentials.
func (a *Application) InteractiveFetchCommand(r domain.Repository) *exec.Cmd {
	return a.Git.InteractiveFetchCommand(r.Location, a.FetchOptions())
}

// Close cancels all running work.
func (a *Application) Close() { a.Scheduler.CancelAll() }

// ExpandedFamilyWarnings reports the families of [ui].expanded_families
// that no repository of repos belongs to. A scan replaces the configured
// families on purpose, so it reports nothing then. The status command does
// not call it because it has no tree.
func (a *Application) ExpandedFamilyWarnings(repos []domain.Repository) []string {
	if a.ScanRoot != "" {
		return nil
	}
	present := make(map[domain.FamilyID]bool)
	for _, r := range repos {
		present[r.Family] = true
	}
	var warnings []string
	for _, f := range a.Config.UI.ExpandedFamilies {
		if !present[domain.FamilyID(f)] {
			warnings = append(warnings, fmt.Sprintf("[ui].expanded_families: no family %q", f))
			present[domain.FamilyID(f)] = true // report a repeated name once
		}
	}
	return warnings
}

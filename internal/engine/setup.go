package engine

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/bluesailor/yikai-panel/internal/settings"
)

// StartEnvironment adds the installer's one-time handoff to a user-requested
// start. Internal StartSite/reload calls deliberately do not repeat it.
func (r *Runtime) StartEnvironment(ctx context.Context) error {
	if err := r.Settings.ApplySetupFile(); err != nil {
		return err
	}
	startPHP := !r.Settings.SkipPHPOnEnvironmentStart
	startMySQL := !r.Settings.SkipMySQLOnEnvironmentStart
	if err := r.startProjectEnvironment(ctx, startPHP, startMySQL); err != nil {
		return err
	}
	if !startPHP || !startMySQL {
		return nil
	}
	return r.CompleteSetupSite(ctx)
}

func (r *Runtime) CompleteSetupSite(ctx context.Context) error {
	s := r.Settings
	if !s.SetupInstallPending {
		return nil
	}
	// Match the original panel: an installation failure is visible and does
	// not retry automatically on every later start.
	s.SetupInstallPending = false
	if err := s.Save(); err != nil {
		s.SetupInstallPending = true
		return err
	}
	site, err := s.Find(settings.DefaultCMSDomain)
	if err == nil && site.Template != "yikaicms" {
		return fmt.Errorf("default site domain is already used; existing project is preserved")
	}
	if err != nil {
		dir := filepath.Join(s.Root, "wwwroot", settings.DefaultCMSDomain)
		php := s.PHPDefault
		if php == "8.0" {
			php = "8.2"
		}
		o := CreateOptions{Name: settings.DefaultCMSDomain, Title: s.SetupSiteName, PHP: php, Database: "mysql80", Template: "php", NoInstall: true}
		if settings.Exists(dir) {
			product, _ := DetectVersion(dir)
			if product != "YikaiCMS" {
				return fmt.Errorf("default site folder contains existing files; preserved without changes")
			}
			o.Template, o.Directory, o.Register = "yikaicms", dir, true
		}
		site, err = r.Create(ctx, o)
		if err != nil {
			return err
		}
	}
	if site.Title == "" {
		site.Title = s.SetupSiteName
	}
	s.SetupSiteName = ""
	if err = s.Save(); err != nil {
		return err
	}
	if err = r.InstallApplication(ctx, site, "yikaicms"); err != nil {
		return fmt.Errorf("default site installation did not complete; use Install application to retry: %w", err)
	}
	r.Log("Default YikaiCMS site installed: " + site.Domain)
	return nil
}

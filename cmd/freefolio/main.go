// FreeFolio is a Markdown editor in the manner of Arc and Zen, drawn in native
// UI by MyGo.
//
//	go run ./cmd/freefolio
//	go run ./cmd/freefolio ask -space Work "why was the release delayed?"
package main

import (
	"log"
	"os"
	"path/filepath"

	"github.com/OUBIGFA/FreeFolio/internal/app"
	"github.com/OUBIGFA/FreeFolio/internal/gitsync"
	"github.com/OUBIGFA/FreeFolio/internal/localresource"
	"github.com/OUBIGFA/FreeFolio/internal/sysproxy"
	// The catalogs of mygo.json's i18n name the languages the installer and
	// the file properties are in; imported, they also give MyGo's own
	// controls and menus those languages.
	_ "github.com/OUBIGFA/FreeFolio/resources/locales"
	"github.com/egoist/mygo"
)

func main() {
	if len(os.Args) > 2 && os.Args[1] == "git-credential" {
		if err := gitsync.CredentialHelper(os.Args[2], os.Stdin, os.Stdout); err != nil {
			os.Exit(1)
		}
		return
	}
	cfg, err := app.DefaultConfig()
	if err != nil {
		if len(os.Args) == 1 {
			showStartupError(err)
		}
		log.Fatal(err)
	}
	if home := os.Getenv("FREEFOLIO_HOME"); home != "" {
		cfg = app.Config{ConfigDir: filepath.Join(home, "config"), DocumentsDir: filepath.Join(home, "spaces")}
	}
	if len(os.Args) > 2 && (os.Args[1] == "moss-worker" || os.Args[1] == "cutout-worker") {
		if err := localresource.LoadVersions(os.Args[2], cfg.ConfigDir); err != nil {
			log.Fatal(err)
		}
	}
	if len(os.Args) > 1 && os.Args[1] == "moss-worker" {
		if len(os.Args) != 4 {
			log.Fatal("invalid speech arguments")
		}
		if err := localresource.SpeechWorker(os.Args[2], os.Args[3], os.Stdin, os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "cutout-worker" {
		if len(os.Args) != 5 {
			log.Fatal("invalid cutout arguments")
		}
		if err := localresource.Worker(os.Args[2], os.Args[3], os.Args[4], os.Stdin, os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}
	// Every HTTP client built on the default transport follows the proxy
	// environment, else the system proxy (upstream 14e92c1).
	sysproxy.Install()
	if code, handled := dispatchCLI(os.Args[1:], cfg, os.Stdin, os.Stdout, os.Stderr); handled {
		os.Exit(code)
	}
	// Claim the instance before reading configuration or space trees so a
	// second launch hands over and exits instead of warming disk caches twice.
	wd, _ := os.Getwd()
	release, handedOff, err := app.ClaimInstance(cfg, os.Args[1:], wd)
	if err != nil {
		showStartupError(err)
		log.Fatal(err)
	}
	if handedOff {
		return
	}
	// Given up as soon as FreeFolio's own shutdown is done, not when the
	// system has destroyed the process, which a driver can hold up.
	defer func() {
		release()
		app.LogLifecycle(cfg, "instance released")
	}()
	mygo.App.SetName("FreeFolio")
	mygo.App.SetPath(mygo.PathUserData, cfg.ConfigDir)
	cfg.DeferStartup = true
	cfg.StartupGuard = true
	cfg.InstanceLocked = true
	cfg.LaunchArgs, cfg.LaunchDir = os.Args[1:], wd
	if err := installCrashLog(cfg.ConfigDir); err != nil {
		log.Printf("could not enable crash logging: %v", err)
	}
	a, err := app.New(cfg)
	if err != nil {
		showStartupError(err)
		log.Fatal(err)
	}
	if err := a.Run(); err != nil {
		showStartupError(err)
		log.Fatal(err)
	}
}

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/OUBIGFA/FreeFolio/internal/app"
	"github.com/OUBIGFA/FreeFolio/internal/clipper"
	"io"
	"os"
	"os/signal"
	"strings"
)

func runNativeHost(cfg app.Config, stdin io.Reader, stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	err := clipper.Serve(ctx, stdin, stdout, func(callCtx context.Context, action string, params json.RawMessage) (any, bool, error) {
		switch action {
		case "clip.ping", "clip.context", "clip.checkUrl", "clip.uploadAsset", "clip.save", "clip.ai", "clip.organize":
		default:
			return nil, false, fmt.Errorf("unsupported clipper action %q", action)
		}
		return app.ExecuteControl(callCtx, cfg, app.ControlRequest{
			Action: action,
			Params: params,
		})
	})
	if err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(stderr, "freefolio native-host:", err)
		return 1
	}
	return 0
}

func runClipperCLI(args []string, cfg app.Config, stdout, stderr io.Writer) int {
	sub := "status"
	rest := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub = args[0]
		rest = args[1:]
	}
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(stderr, "freefolio clipper:", err)
		return 1
	}
	switch sub {
	case "status":
		fs := flag.NewFlagSet("clipper status", flag.ContinueOnError)
		fs.SetOutput(stderr)
		asJSON := fs.Bool("json", false, "output JSON")
		if err := parseFlexible(fs, rest); err != nil {
			return 2
		}
		targets := clipper.DetectBrowsers(home, cfg.ConfigDir)
		if *asJSON {
			writeJSON(stdout, map[string]any{
				"hostName":           clipper.HostName,
				"defaultExtensionId": clipper.DefaultExtensionID,
				"browsers":           targets,
			})
			return 0
		}
		for _, t := range targets {
			state := "not detected"
			if t.Installed {
				state = "installed"
			} else if t.Detected {
				state = "detected (not installed)"
			}
			fmt.Fprintf(stdout, "%-10s %s\n", t.Name, state)
		}
		return 0

	case "install":
		fs := flag.NewFlagSet("clipper install", flag.ContinueOnError)
		fs.SetOutput(stderr)
		extIDs := fs.String("ext-id", "", "optional comma-separated extra Chrome extension IDs")
		bin := fs.String("bin", "", "optional explicit FreeFolio executable path")
		asJSON := fs.Bool("json", false, "output JSON")
		if err := parseFlexible(fs, rest); err != nil {
			return 2
		}
		binPath := strings.TrimSpace(*bin)
		if binPath == "" {
			binPath = currentBinaryCommand()
		}
		var extra []string
		if strings.TrimSpace(*extIDs) != "" {
			for _, part := range strings.Split(*extIDs, ",") {
				if id, ok := clipper.ParseExtensionID(part); ok {
					extra = append(extra, id)
				}
			}
		}
		res, instErr := clipper.InstallHost(home, cfg.ConfigDir, binPath, extra)
		if instErr != nil {
			fmt.Fprintln(stderr, "freefolio clipper install:", instErr)
			return 1
		}
		if *asJSON {
			writeJSON(stdout, res)
			return 0
		}
		fmt.Fprintf(stdout, "Installed %s for %d browser(s): %s\n", clipper.HostName, res.InstalledCount, res.ManifestPath)
		for _, w := range res.Warnings {
			fmt.Fprintln(stderr, "warning:", w)
		}
		return 0

	case "uninstall":
		fs := flag.NewFlagSet("clipper uninstall", flag.ContinueOnError)
		fs.SetOutput(stderr)
		asJSON := fs.Bool("json", false, "output JSON")
		if err := parseFlexible(fs, rest); err != nil {
			return 2
		}
		removed, rmErr := clipper.UninstallHost(home, cfg.ConfigDir)
		if rmErr != nil {
			fmt.Fprintln(stderr, "freefolio clipper uninstall:", rmErr)
			return 1
		}
		if *asJSON {
			writeJSON(stdout, map[string]any{"removed": removed})
			return 0
		}
		fmt.Fprintf(stdout, "Removed %d browser Native Messaging registration(s).\n", removed)
		return 0

	default:
		fmt.Fprintf(stderr, "freefolio clipper: unknown subcommand %q (use status, install, or uninstall)\n", sub)
		return 2
	}
}

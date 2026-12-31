// SPDX-FileCopyrightText: 2021-2025 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package main

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"runtime"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"

	urfave "github.com/urfave/cli/v3"
	"go.lucor.dev/paw/internal/agent"
	"go.lucor.dev/paw/internal/cli"
	"go.lucor.dev/paw/internal/icon"
	"go.lucor.dev/paw/internal/logging"
	"go.lucor.dev/paw/internal/nativehost"
	"go.lucor.dev/paw/internal/storage"
	"go.lucor.dev/paw/internal/ui"
)

const nativeMessagingCommand = "native-messaging"

// appType detects the application type from the command line arguments and the runtime
type appType struct {
	args []string
}

// IsCLI returns true if the application is a CLI app
func (a *appType) IsCLI() bool {
	return len(a.args) > 1 && a.args[1] == "cli"
}

// IsGUI returns true if the application is a GUI app
func (a *appType) IsGUI() bool {
	return !a.IsCLI()
}

// IsMobile returns true if the application is running on a mobile device
func (a *appType) IsMobile() bool {
	return runtime.GOOS == "android" || runtime.GOOS == "ios"
}

// IsWindowsOS returns true if the application is running on Windows
func (a *appType) IsWindowsOS() bool {
	return runtime.GOOS == "windows"
}

func main() {
	os.Exit(run())
}

// run dispatches browser hosts before normal startup, then configures Paw's CLI or GUI.
func run() int {
	if len(os.Args) > 1 && os.Args[1] == nativeMessagingCommand {
		return runNativeMessaging()
	}
	if recognized, valid := nativehost.BrowserInvocation(os.Args[1:], runtime.GOOS); recognized {
		if !valid {
			fmt.Fprintln(os.Stderr, "Paw rejected an invalid browser Native Messaging invocation")
			return cli.ExitCodeApplicationError
		}
		return runNativeMessaging()
	}
	at := &appType{args: os.Args}
	// handle application start: CLI, GUI
	if at.IsCLI() && at.IsMobile() {
		fmt.Fprintln(os.Stderr, "Error: CLI app is unsupported on this OS")
		return cli.ExitCodeApplicationError
	}

	if !at.IsCLI() && at.IsWindowsOS() {
		// On Windows, to ship a single binary for GUI and CLI we need to build as
		// "console binary" and detach the console when running as GUI
		ui.DetachConsole()
	}

	fyneApp := app.NewWithID(ui.AppID)
	fyneApp.SetIcon(icon.PawIcon)
	s, err := storage.NewAppStorage(fyneApp)
	if err != nil {
		slog.Error("could not initialize storage", "component", "app", "error", err)
		fmt.Fprintf(os.Stderr, "Paw could not start: %v\n", err)
		return cli.ExitCodeApplicationError
	}
	defer s.Close()
	if logFile := configureLogger(s, at.IsMobile(), os.Stderr); logFile != nil {
		defer logFile.Close()
	}

	if at.IsCLI() {
		// Run the CLI app
		if err := cli.Run(os.Args, s); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %s\n", err)
			return cliErrorExitCode(err)
		}
		return cli.ExitCodeSuccess
	}

	// check for running instance looking at the health service
	if ui.HealthServiceCheck(s) {
		fmt.Fprintln(os.Stderr, "Paw GUI is already running")
		return cli.ExitCodeApplicationError
	}
	// Registration is per-user and belongs to GUI startup; CLI and native hosts do not touch browser settings.
	for _, err := range nativehost.Register() {
		slog.Warn("could not register browser Native Messaging host", "component", "nativehost", "error", err)
	}
	// start the health service
	go ui.HealthService(s)

	// agent could be already running (e.g. from CLI)
	// if not, start it
	var agentType agent.Type
	c, err := agent.NewClient(s.SocketPawPath())
	if err == nil {
		agentType, _ = c.Type()
		_ = c.Close()
	}

	// start the GUI agent if not already running
	var server *agent.Server

	// create window and run the app
	w := fyneApp.NewWindow(ui.AppTitle)
	w.SetMaster()
	w.Resize(fyne.NewSize(ui.DefaultWindowWidth, ui.DefaultWindowHeight))
	content, callbacks := ui.MakeApp(s, w)
	w.SetContent(content)
	if agentType.IsZero() {
		guiAgent := agent.NewGUI(callbacks)
		defer guiAgent.Close()
		server, err = agent.Start(guiAgent, s)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Paw could not start its agent: %v\n", err)
			return cli.ExitCodeApplicationError
		}
	}
	if server != nil {
		go func() {
			if err := server.Serve(); err != nil {
				slog.Error("agent stopped", "component", "app", "error", err)
			}
		}()
	}
	w.ShowAndRun()
	return cli.ExitCodeSuccess
}

// runNativeMessaging starts before Fyne and storage setup so binary framing does
// not create application files or initialize a GUI. It writes diagnostics only
// to stderr because stdout carries Native Messaging frames.
func runNativeMessaging() int {
	if runtime.GOOS == "android" || runtime.GOOS == "ios" {
		fmt.Fprintln(os.Stderr, "Paw native messaging is unsupported on this OS")
		return cli.ExitCodeApplicationError
	}
	if err := nativehost.Run(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "Paw native messaging host failed")
		return cli.ExitCodeApplicationError
	}
	return cli.ExitCodeSuccess
}

// cliErrorExitCode returns the exit code carried by a CLI error.
func cliErrorExitCode(err error) int {
	var exitCoder urfave.ExitCoder
	if errors.As(err, &exitCoder) {
		return exitCoder.ExitCode()
	}
	return cli.ExitCodeApplicationError
}

func configureLogger(store *storage.FileStorage, mobile bool, stderr io.Writer) io.Closer {
	if mobile {
		if err := logging.Configure(stderr); err != nil {
			configureFallbackLogger(stderr)
			slog.Warn("could not configure logger", "component", "app", "error", err)
		}
		return nil
	}

	logFile, err := store.OpenLogFile(os.Getenv("PAW_LOG_FILE"))
	if err != nil {
		configureFallbackLogger(stderr)
		slog.Warn("could not initialize file logging", "component", "app", "error", err)
		return nil
	}
	if err := logging.Configure(logFile); err != nil {
		_ = logFile.Close()
		configureFallbackLogger(stderr)
		slog.Warn("could not configure logger", "component", "app", "error", err)
		return nil
	}
	return logFile
}

func configureFallbackLogger(stderr io.Writer) {
	slog.SetDefault(slog.New(slog.NewTextHandler(stderr, nil)))
}

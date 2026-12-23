// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

// These tests need isolated Unix socket paths. PAW_HOME cannot isolate the
// fixed Windows control pipe, so this file is excluded on Windows.
//go:build darwin || freebsd || linux

package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/agent"
	"go.lucor.dev/paw/internal/browser"
	"go.lucor.dev/paw/internal/cli"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/nativehost"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/storage"
)

const (
	cliProcessHelperEnv    = "PAW_TEST_CLI_PROCESS"
	cliProcessArgsEnv      = "PAW_TEST_CLI_ARGS"
	cliProcessAgentEnv     = "PAW_TEST_CLI_AGENT"
	nativeProcessHelperEnv = "PAW_TEST_NATIVE_PROCESS"
	nativeProcessRoleEnv   = "PAW_TEST_NATIVE_ROLE"
	nativeProcessArgsEnv   = "PAW_TEST_NATIVE_ARGS"
)

// TestCLIProcessHelper runs subprocess entry points used by CLI and native host tests.
func TestCLIProcessHelper(t *testing.T) {
	if os.Getenv(nativeProcessHelperEnv) == "1" {
		if os.Getenv(nativeProcessRoleEnv) == "agent" {
			store, err := storage.NewFileStorage("")
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(cli.ExitCodeApplicationError)
			}
			serverAgent := agent.NewGUI(agent.GUICallbacks{
				// AuthorizeBrowser grants consent for the native host fixture.
				AuthorizeBrowser: func(_ context.Context, _ uint64, _ string) (uint64, string) {
					return 1, ""
				},
				SearchBrowser: func(_ context.Context, _ uint64, params browser.SearchParams) (browser.SearchResult, string) {
					return browser.SearchResult{
						Vaults: []browser.Vault{{
							ID:    "v",
							Name:  "Personal",
							Icon:  "paw",
							Color: "none",
						}},
						Logins: []browser.Login{{
							VaultID: "v",
							Title:   params.Query,
							URLs:    []string{},
						}},
						Theme: model.DefaultTheme,
					}, ""
				},
				// GetLogin returns only the password requested by the copy operation.
				GetLogin: func(_ context.Context, _ uint64, _ browser.LoginGetParams) (browser.LoginGetResult, string) {
					return browser.LoginGetResult{
						Password: "process-secret",
					}, ""
				},
			})
			if err := agent.Run(serverAgent, store); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(cli.ExitCodeApplicationError)
			}
			os.Exit(cli.ExitCodeSuccess)
		}
		nativeArgs := strings.Split(os.Getenv(nativeProcessArgsEnv), "\x1f")
		if nativeArgs[0] == "" {
			nativeArgs = []string{nativeMessagingCommand}
		}
		os.Args = append([]string{"paw"}, nativeArgs...)
		os.Exit(run())
	}
	if os.Getenv(cliProcessHelperEnv) != "1" {
		return
	}
	args := strings.Split(os.Getenv(cliProcessArgsEnv), "\x1f")
	os.Args = append([]string{"paw", "cli"}, args...)

	if os.Getenv(cliProcessAgentEnv) == "1" {
		store, err := storage.NewFileStorage(filepath.Join(os.Getenv(paw.ENV_HOME), ".paw"))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(cli.ExitCodeApplicationError)
		}
		server, err := agent.Start(agent.NewCLI(), store)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(cli.ExitCodeApplicationError)
		}
		go func() {
			if err := server.Serve(); err != nil {
				fmt.Fprintln(os.Stderr, err)
			}
		}()
	}
	os.Exit(run())
}

// TestNativeMessagingProcessUsesOneConsentConnection exercises the executable entry point.
func TestNativeMessagingProcessUsesOneConsentConnection(t *testing.T) {
	home := newNativeProcessHome(t)
	t.Setenv(paw.ENV_HOME, home)
	newNativeAgentProcess(t, home)

	host := newNativeHostProcess(t, home)
	stdin, err := host.StdinPipe()
	require.NoError(t, err)
	stdout, err := host.StdoutPipe()
	require.NoError(t, err)
	var stderr bytes.Buffer
	host.Stderr = &stderr
	require.NoError(t, host.Start())
	t.Cleanup(func() { stopNativeProcess(t, host) })

	requests := [][]byte{
		[]byte(`{"action":"session.authorize","params":{}}`),
		[]byte(`{"action":"login.search","params":{"query":"Example"}}`),
		[]byte(`{"action":"login.get","params":{"vault_id":"v","item_id":"i","mode":"copy","fields":["password"]}}`),
		[]byte(`{"action":"unknown.action","params":{}}`),
		[]byte("{"),
	}
	for index, request := range requests {
		require.NoError(t, browser.WriteNativeMessage(stdin, request))
		frame, err := browser.ReadNativeMessage(stdout)
		require.NoError(t, err)
		response, err := browser.DecodeResponse(frame)
		require.NoError(t, err)
		switch index {
		case 0:
			require.True(t, response.Result.Authorized)
		case 1:
			require.Equal(t, "Example", response.Result.Search.Logins[0].Title)
		case 2:
			require.Empty(t, response.Result.Get.Username)
			require.Equal(t, "process-secret", response.Result.Get.Password)
		case 3:
			require.Equal(t, browser.CodeUnsupportedAction, response.Error.Code)
		case 4:
			require.Equal(t, browser.CodeInvalidRequest, response.Error.Code)
		}
	}
	require.NoError(t, stdin.Close())
	remaining, err := io.ReadAll(stdout)
	require.NoError(t, err)
	require.Empty(t, remaining)
	require.NoError(t, host.Wait())
	require.Empty(t, stderr.String())

	newHost := newNativeHostProcess(t, home)
	newInput, err := newHost.StdinPipe()
	require.NoError(t, err)
	newOutput, err := newHost.StdoutPipe()
	require.NoError(t, err)
	var newStderr bytes.Buffer
	newHost.Stderr = &newStderr
	require.NoError(t, newHost.Start())
	t.Cleanup(func() { stopNativeProcess(t, newHost) })
	require.NoError(t, browser.WriteNativeMessage(newInput, requests[1]))
	require.NoError(t, newInput.Close())
	frame, err := browser.ReadNativeMessage(newOutput)
	require.NoError(t, err)
	response, err := browser.DecodeResponse(frame)
	require.NoError(t, err)
	require.Equal(t, browser.CodeAuthorizationRequired, response.Error.Code)
	remaining, err = io.ReadAll(newOutput)
	require.NoError(t, err)
	require.Empty(t, remaining)
	require.NoError(t, newHost.Wait())
	require.Empty(t, newStderr.String())
}

// TestNativeMessagingProcessAvoidsApplicationStartup checks protocol-only output and no storage creation.
func TestNativeMessagingProcessAvoidsApplicationStartup(t *testing.T) {
	home := filepath.Join(newNativeProcessHome(t), "missing-home")
	t.Setenv(paw.ENV_HOME, home)
	host := newNativeHostProcess(t, home)
	stdin, err := host.StdinPipe()
	require.NoError(t, err)
	stdout, err := host.StdoutPipe()
	require.NoError(t, err)
	var stderr bytes.Buffer
	host.Stderr = &stderr
	require.NoError(t, host.Start())
	t.Cleanup(func() { stopNativeProcess(t, host) })
	request, err := browser.EncodeAuthorize()
	require.NoError(t, err)
	require.NoError(t, browser.WriteNativeMessage(stdin, request))
	require.NoError(t, stdin.Close())
	frame, err := browser.ReadNativeMessage(stdout)
	require.NoError(t, err)
	response, err := browser.DecodeResponse(frame)
	require.NoError(t, err)
	require.Equal(t, browser.CodeIntegrationUnavailable, response.Error.Code)
	remaining, err := io.ReadAll(stdout)
	require.NoError(t, err)
	require.Empty(t, remaining)
	require.NoError(t, host.Wait())
	require.Empty(t, stderr.String())
	require.NoDirExists(t, home)
}

// TestBrowserNativeMessagingProcessAvoidsApplicationStartup checks browser launches skip desktop setup.
func TestBrowserNativeMessagingProcessAvoidsApplicationStartup(t *testing.T) {
	for _, launch := range []struct {
		name string
		args string
	}{
		{name: "chrome", args: "chrome-extension://" + nativehost.ChromeExtensionID + "/"},
		{name: "firefox", args: filepath.Join(os.TempDir(), "isolated native host", nativehost.ManifestFilename) + "\x1f" + nativehost.FirefoxExtensionID},
	} {
		t.Run(launch.name, func(t *testing.T) {
			home := filepath.Join(newNativeProcessHome(t), "missing-home")
			config := filepath.Join(t.TempDir(), "browser-config")
			t.Setenv(paw.ENV_HOME, home)
			cmd := newNativeHostProcess(t, home)
			cmd.Env = replaceProcessEnv(cmd.Env, nativeProcessArgsEnv, launch.args)
			cmd.Env = replaceProcessEnv(cmd.Env, "XDG_CONFIG_HOME", config)
			output, err := cmd.CombinedOutput()
			require.NoError(t, err, "%s", output)
			require.NoDirExists(t, home)
			require.NoDirExists(t, config)
		})
	}
}

// TestMalformedBrowserInvocationDoesNotStartGUI checks invalid browser arguments never fall through.
func TestMalformedBrowserInvocationDoesNotStartGUI(t *testing.T) {
	home := filepath.Join(newNativeProcessHome(t), "missing-home")
	config := filepath.Join(t.TempDir(), "browser-config")
	t.Setenv(paw.ENV_HOME, home)
	cmd := newNativeHostProcess(t, home)
	cmd.Env = replaceProcessEnv(cmd.Env, nativeProcessArgsEnv, "chrome-extension://unauthorized/")
	cmd.Env = replaceProcessEnv(cmd.Env, "XDG_CONFIG_HOME", config)
	output, err := cmd.CombinedOutput()
	require.Error(t, err)
	require.Contains(t, string(output), "rejected an invalid browser Native Messaging invocation")
	require.NoDirExists(t, home)
	require.NoDirExists(t, config)
}

// newNativeProcessHome creates a short path that fits Unix socket limits.
func newNativeProcessHome(t *testing.T) string {
	t.Helper()
	home, err := os.MkdirTemp("/tmp", "paw-native-")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(home)) })
	return home
}

// newNativeAgentProcess starts the test GUI agent on Paw's real control socket.
func newNativeAgentProcess(t *testing.T, home string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCLIProcessHelper$")
	cmd.Env = nativeProcessEnvironment(home, "agent")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { stopNativeProcess(t, cmd) })
	socketPath, err := storage.DefaultPawSocketPath()
	require.NoError(t, err)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		client, err := agent.NewBrowserClient(socketPath)
		if err == nil {
			_ = client.Close()
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("test agent did not open the Paw control socket")
}

// newNativeHostProcess prepares a child process using the native-messaging entry point.
func newNativeHostProcess(t *testing.T, home string) *exec.Cmd {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCLIProcessHelper$")
	cmd.Env = nativeProcessEnvironment(home, "host")
	return cmd
}

// nativeProcessEnvironment configures an isolated native host or agent subprocess.
func nativeProcessEnvironment(home, role string) []string {
	env := os.Environ()
	env = replaceProcessEnv(env, nativeProcessHelperEnv, "1")
	env = replaceProcessEnv(env, nativeProcessRoleEnv, role)
	env = replaceProcessEnv(env, paw.ENV_HOME, home)
	env = replaceProcessEnv(env, "HOME", home)
	return env
}

// stopNativeProcess terminates and reaps a still-running test subprocess.
func stopNativeProcess(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	if cmd.Process == nil || cmd.ProcessState != nil {
		return
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
}

func TestCLIProcessDoesNotInstallBrowserManifests(t *testing.T) {
	cmd, home := newCLIProcess(t, []string{"version"}, false)
	cmd.Env = replaceProcessEnv(cmd.Env, "XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)
	require.Contains(t, string(output), "paw cli version")

	for _, path := range []string{
		filepath.Join(".config", "google-chrome", "NativeMessagingHosts", nativehost.ManifestFilename),
		filepath.Join(".config", "chromium", "NativeMessagingHosts", nativehost.ManifestFilename),
		filepath.Join(".mozilla", "native-messaging-hosts", nativehost.ManifestFilename),
	} {
		_, err := os.Lstat(filepath.Join(home, path))
		require.ErrorIs(t, err, os.ErrNotExist, "%s", path)
	}
}

// TestCLIProcessShellCompletion checks native completion through the CLI entry point.
func TestCLIProcessShellCompletion(t *testing.T) {
	code, stdout, stderr := runCLIProcess(t, []string{"--generate-shell-completion"}, false)
	require.Equal(t, cli.ExitCodeSuccess, code)
	require.Contains(t, stdout, "\nunlock:Unlock a vault")
	require.Empty(t, stderr)

	code, stdout, stderr = runCLIProcess(t, []string{"agent", "--generate-shell-completion"}, false)
	require.Equal(t, cli.ExitCodeSuccess, code)
	require.Contains(t, stdout, "sessions:List active sessions")
	require.Empty(t, stderr)

	for shell, registration := range map[string]string{
		"bash": "-F __paw_bash_autocomplete paw",
		"zsh":  "compdef _paw paw",
		"fish": "complete -c paw -f",
	} {
		t.Run(shell, func(t *testing.T) {
			code, stdout, stderr := runCLIProcess(t, []string{"completion", shell}, false)
			require.Equal(t, cli.ExitCodeSuccess, code)
			require.Contains(t, stdout, registration)
			require.Empty(t, stderr)
		})
	}
}

func TestCLIProcessExitCodes(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		startAgent bool
		wantCode   int
		wantOutput string
		wantError  string
	}{
		{
			name:       "success",
			args:       []string{"version"},
			wantCode:   cli.ExitCodeSuccess,
			wantOutput: "paw cli version",
		},
		{
			name:       "empty results",
			args:       []string{"agent", "sessions"},
			startAgent: true,
			wantCode:   cli.ExitCodeSuccess,
		},
		{
			name:      "missing argument",
			args:      []string{"init"},
			wantCode:  cli.ExitCodeInvalidArguments,
			wantError: "Error: invalid arguments: missing required arguments: NAME",
		},
		{
			name:      "extra argument",
			args:      []string{"agent", "start", "extra"},
			wantCode:  cli.ExitCodeInvalidArguments,
			wantError: "Error: invalid arguments: unexpected arguments; usage: paw cli agent start",
		},
		{
			name:      "invalid flag",
			args:      []string{"version", "--invalid"},
			wantCode:  cli.ExitCodeInvalidArguments,
			wantError: "Error: flag provided but not defined: -invalid",
		},
		{
			name:      "invalid flag value",
			args:      []string{"unlock", "--lifetime=-1s", "vault"},
			wantCode:  cli.ExitCodeInvalidArguments,
			wantError: "lifetime cannot be negative",
		},
		{
			name:      "application error",
			args:      []string{"ls"},
			wantCode:  cli.ExitCodeApplicationError,
			wantError: "Error: no vaults found.",
		},
		{
			name:      "slash title reaches vault lookup",
			args:      []string{"show", "vault/note/a/b"},
			wantCode:  cli.ExitCodeApplicationError,
			wantError: "vault \"vault\" does not exist",
		},
		{
			name:      "terminal unavailable",
			args:      []string{"init", "vault"},
			wantCode:  cli.ExitCodeApplicationError,
			wantError: "Error: interactive prompt requires stdin to be a terminal",
		},
		{
			name:      "sync terminal unavailable",
			args:      []string{"sync", "vault"},
			wantCode:  cli.ExitCodeApplicationError,
			wantError: "Error: interactive prompt requires stdin to be a terminal",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			code, stdout, stderr := runCLIProcess(t, test.args, test.startAgent)
			require.Equal(t, test.wantCode, code, "stdout: %q; stderr: %q", stdout, stderr)
			require.Contains(t, stdout, test.wantOutput)
			if test.wantError == "" {
				require.Empty(t, stderr)
			} else {
				require.Empty(t, stdout)
				require.Contains(t, stderr, test.wantError)
			}
		})
	}
}

func TestCLIProcessCtrlCExitCode(t *testing.T) {
	cmd, home := newCLIProcess(t, []string{"agent", "start"}, false)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	require.NoError(t, cmd.Start())
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	socketPath := filepath.Join(home, ".paw", "agent.sock")
	deadline := time.NewTimer(10 * time.Second)
	ticker := time.NewTicker(20 * time.Millisecond)
	defer deadline.Stop()
	defer ticker.Stop()
	for {
		if _, err := os.Stat(socketPath); err == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("agent process exited before opening its socket: %v; stdout: %s; stderr: %s", err, stdout.String(), stderr.String())
		case <-deadline.C:
			_ = cmd.Process.Kill()
			<-done
			t.Fatal("agent process did not open its socket")
		case <-ticker.C:
		}
	}
	require.NoError(t, cmd.Process.Signal(os.Interrupt))
	select {
	case err := <-done:
		var exitError *exec.ExitError
		require.ErrorAs(t, err, &exitError)
		require.True(t, exitError.ProcessState.Sys().(syscall.WaitStatus).Signaled())
		require.Equal(t, syscall.SIGINT, exitError.ProcessState.Sys().(syscall.WaitStatus).Signal())
		require.Empty(t, stdout.String())
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		<-done
		t.Fatal("agent process did not exit after Ctrl+C")
	}
}

func TestCLIProcessHuhEscapeKeepsSuccessExitCode(t *testing.T) {
	script, err := exec.LookPath("script")
	require.NoError(t, err, "the process test requires the system script utility")
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("script command syntax is supported on macOS and Linux")
	}

	_, home := newCLIProcess(t, []string{"init", "cancelled"}, false)
	var process *exec.Cmd
	command := shellQuote(os.Args[0]) + " -test.run=^TestCLIProcessHelper$"
	if runtime.GOOS == "darwin" {
		process = exec.Command(script, "-q", "/dev/null", os.Args[0], "-test.run=^TestCLIProcessHelper$")
	} else {
		process = exec.Command(script, "-q", "-e", "-c", command, "/dev/null")
	}
	process.Env = cliProcessEnvironment(home, []string{"init", "cancelled"}, false)
	stdin, err := process.StdinPipe()
	require.NoError(t, err)
	stdout, err := process.StdoutPipe()
	require.NoError(t, err)
	var output bytes.Buffer
	var stderr bytes.Buffer
	process.Stderr = &stderr
	require.NoError(t, process.Start())

	formReady := make(chan struct{}, 1)
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		buf := make([]byte, 512)
		for {
			n, readErr := stdout.Read(buf)
			if n > 0 {
				_, _ = output.Write(buf[:n])
				if bytes.Contains(output.Bytes(), []byte("\x1b[?25l")) {
					select {
					case formReady <- struct{}{}:
					default:
					}
				}
			}
			if readErr != nil {
				return
			}
		}
	}()
	done := make(chan error, 1)
	go func() { done <- process.Wait() }()
	select {
	case <-formReady:
		_, err = stdin.Write([]byte{0x1b})
		require.NoError(t, err)
	case err = <-done:
		<-readerDone
		t.Fatalf("interactive form exited before it could be canceled: %v; output: %s; stderr: %s", err, output.String(), stderr.String())
	case <-time.After(10 * time.Second):
		_ = process.Process.Kill()
		<-done
		<-readerDone
		t.Fatalf("interactive form did not start; output bytes: %d; stderr: %s", output.Len(), stderr.String())
	}
	select {
	case err = <-done:
		_ = stdin.Close()
		<-readerDone
		require.NoError(t, err)
	case <-time.After(10 * time.Second):
		_ = stdin.Close()
		_ = process.Process.Kill()
		<-done
		<-readerDone
		t.Fatal("interactive form did not exit after Esc")
	}
}

// runCLIProcess executes the CLI helper and captures its exit code and output.
func runCLIProcess(t *testing.T, args []string, startAgent bool) (int, string, string) {
	t.Helper()
	cmd, _ := newCLIProcess(t, args, startAgent)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		return cli.ExitCodeSuccess, stdout.String(), stderr.String()
	}
	var exitError *exec.ExitError
	require.ErrorAs(t, err, &exitError)
	return exitError.ExitCode(), stdout.String(), stderr.String()
}

// newCLIProcess prepares an isolated CLI subprocess environment.
func newCLIProcess(t *testing.T, args []string, startAgent bool) (*exec.Cmd, string) {
	t.Helper()
	home, err := os.MkdirTemp("/tmp", "paw-cli-")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(home)) })
	require.NoError(t, os.MkdirAll(filepath.Join(home, "Library", "Caches"), 0o700))
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".cache"), 0o700))
	cmd := exec.Command(os.Args[0], "-test.run=^TestCLIProcessHelper$")
	cmd.Env = cliProcessEnvironment(home, args, startAgent)
	return cmd, home
}

// cliProcessEnvironment returns environment variables for a CLI subprocess.
func cliProcessEnvironment(home string, args []string, startAgent bool) []string {
	env := os.Environ()
	env = replaceProcessEnv(env, cliProcessHelperEnv, "1")
	env = replaceProcessEnv(env, cliProcessArgsEnv, strings.Join(args, "\x1f"))
	agentValue := "0"
	if startAgent {
		agentValue = "1"
	}
	env = replaceProcessEnv(env, cliProcessAgentEnv, agentValue)
	env = replaceProcessEnv(env, paw.ENV_HOME, home)
	env = replaceProcessEnv(env, "HOME", home)
	return replaceProcessEnv(env, "TERM", "xterm-256color")
}

// replaceProcessEnv sets one variable in an environment slice.
func replaceProcessEnv(env []string, name, value string) []string {
	updated := make([]string, 0, len(env)+1)
	prefix := name + "="
	for _, entry := range env {
		if !strings.HasPrefix(entry, prefix) {
			updated = append(updated, entry)
		}
	}
	return append(updated, prefix+value)
}

// shellQuote quotes a value for use in a shell command.
func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

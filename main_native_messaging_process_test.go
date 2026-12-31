// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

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
	"strings"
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
	test "go.lucor.dev/paw/internal/test"
)

const (
	// nativeProcessHelperEnv enables the subprocess entry point only for a test child.
	nativeProcessHelperEnv = "PAW_TEST_NATIVE_PROCESS"
	// nativeProcessRoleEnv selects the fixture agent or Native Messaging host.
	nativeProcessRoleEnv = "PAW_TEST_NATIVE_ROLE"
	// nativeProcessArgsEnv carries the browser invocation arguments.
	nativeProcessArgsEnv = "PAW_TEST_NATIVE_ARGS"
)

// TestNativeMessagingProcessHelper runs the fixture agent or the real host in a child process.
func TestNativeMessagingProcessHelper(t *testing.T) {
	if os.Getenv(nativeProcessHelperEnv) != "1" {
		return
	}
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
			// SearchBrowser returns a synthetic login for the requested query.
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
			// ViewLogin verifies both IDs over the existing control connection.
			ViewLogin: func(_ context.Context, generation uint64, params browser.LoginViewParams) string {
				if generation != 1 || params.VaultID != "v" || params.ItemID != "i" {
					return browser.CodeLoginUnavailable
				}
				return ""
			},
			// NewLogin verifies optional defaults on the same authorized connection.
			NewLogin: func(_ context.Context, generation uint64, params browser.LoginNewParams) string {
				if generation != 1 || params.VaultID != "v" || params.Title != "Sign in" || params.URL != "https://example.org" {
					return browser.CodeInvalidRequest
				}
				return ""
			},
			// AddLoginWebsite checks the canonical origin on the authorized connection.
			AddLoginWebsite: func(_ context.Context, generation uint64, params browser.LoginAddWebsiteParams) string {
				if generation != 1 || params.VaultID != "v" || params.ItemID != "i" || params.URL != "https://example.org" {
					return browser.CodeLoginUnavailable
				}
				return ""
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

// TestNativeMessagingProcessUsesOneConsentConnection exercises the executable entry point.
func TestNativeMessagingProcessUsesOneConsentConnection(t *testing.T) {
	home := test.ShortSocketTempDir(t, "paw-native-")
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
		[]byte(`{"action":"login.view","params":{"vault_id":"v","item_id":"i"}}`),
		[]byte(`{"action":"login.add_website","params":{"vault_id":"v","item_id":"i","url":"https://EXAMPLE.org:443"}}`),
		[]byte(`{"action":"login.new","params":{"vault_id":"v","title":"Sign in","url":"https://EXAMPLE.org:443"}}`),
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
		case 3, 4, 5:
			require.JSONEq(t, `{"result":{"opened":true}}`, string(frame))
		case 6:
			require.Equal(t, browser.CodeUnsupportedAction, response.Error.Code)
		case 7:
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
	require.NoError(t, browser.WriteNativeMessage(newInput, requests[5]))
	require.NoError(t, newInput.Close())
	frame, err := browser.ReadNativeMessage(newOutput)
	require.NoError(t, err)
	response, err := browser.DecodeResponse(frame)
	require.NoError(t, err)
	require.Equal(t, browser.CodeAuthorizationRequired, response.Error.Code)
	frame, err = browser.ReadNativeMessage(newOutput)
	require.NoError(t, err)
	require.JSONEq(t, `{"error":{"code":"authorization_required"}}`, string(frame))
	remaining, err = io.ReadAll(newOutput)
	require.NoError(t, err)
	require.Empty(t, remaining)
	require.NoError(t, newHost.Wait())
	require.Empty(t, newStderr.String())
}

// TestNativeMessagingProcessAvoidsApplicationStartup checks protocol-only output and no storage creation.
func TestNativeMessagingProcessAvoidsApplicationStartup(t *testing.T) {
	home := filepath.Join(test.ShortSocketTempDir(t, "paw-native-"), "missing-home")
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
		{
			name: "chrome",
			args: "chrome-extension://" + nativehost.ChromeExtensionID + "/",
		},
		{
			name: "firefox",
			args: filepath.Join(os.TempDir(), "isolated native host", nativehost.ManifestFilename) + "\x1f" + nativehost.FirefoxExtensionID,
		},
	} {
		t.Run(launch.name, func(t *testing.T) {
			home := filepath.Join(test.ShortSocketTempDir(t, "paw-native-"), "missing-home")
			config := filepath.Join(test.TempDir(t), "browser-config")
			t.Setenv(paw.ENV_HOME, home)
			cmd := newNativeHostProcess(t, home)
			cmd.Env = append(cmd.Env, nativeProcessArgsEnv+"="+launch.args)
			cmd.Env = append(cmd.Env, "XDG_CONFIG_HOME="+config)
			output, err := cmd.CombinedOutput()
			require.NoError(t, err, "%s", output)
			require.NoDirExists(t, home)
			require.NoDirExists(t, config)
		})
	}
}

// TestMalformedBrowserInvocationDoesNotStartGUI checks invalid browser arguments never fall through.
func TestMalformedBrowserInvocationDoesNotStartGUI(t *testing.T) {
	home := filepath.Join(test.ShortSocketTempDir(t, "paw-native-"), "missing-home")
	config := filepath.Join(test.TempDir(t), "browser-config")
	t.Setenv(paw.ENV_HOME, home)
	cmd := newNativeHostProcess(t, home)
	cmd.Env = append(cmd.Env, nativeProcessArgsEnv+"=chrome-extension://unauthorized/")
	cmd.Env = append(cmd.Env, "XDG_CONFIG_HOME="+config)
	output, err := cmd.CombinedOutput()
	require.Error(t, err)
	require.Contains(t, string(output), "rejected an invalid browser Native Messaging invocation")
	require.NoDirExists(t, home)
	require.NoDirExists(t, config)
}

// newNativeAgentProcess starts the test GUI agent on Paw's real control socket.
func newNativeAgentProcess(t *testing.T, home string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestNativeMessagingProcessHelper$")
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
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestNativeMessagingProcessHelper$")
	cmd.Env = nativeProcessEnvironment(home, "host")
	return cmd
}

// nativeProcessEnvironment configures an isolated native host or agent subprocess.
func nativeProcessEnvironment(home, role string) []string {
	return append(test.ProcessEnv(home),
		nativeProcessHelperEnv+"=1",
		nativeProcessRoleEnv+"="+role,
	)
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

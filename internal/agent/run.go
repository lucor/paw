// Copyright 2023 the Paw Authors. All rights reserved.
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

// Copyright 2020 Google LLC
//
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file or at
// https://developers.google.com/open-source/licenses/bsd

// Code in this file has been adapted from https://github.com/FiloSottile/yubikey-agent/blob/v0.1.6/main.go#L77
// released under the above license

package agent

import (
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"go.lucor.dev/paw/internal/storage"
	"golang.org/x/term"
)

// Server serves SSH and Paw control requests through their bound sockets.
type Server struct {
	agent         *Agent
	sshListener   net.Listener
	pawListener   net.Listener
	connectionsMu sync.Mutex
	connections   map[net.Conn]struct{}
	handlers      sync.WaitGroup
}

// Start prepares and binds both sockets while holding the storage startup lock.
func Start(a *Agent, store *storage.FileStorage) (*Server, error) {
	sshSocketPath, pawSocketPath, startupLock, err := store.PrepareAgentSockets()
	if err != nil {
		return nil, err
	}
	if term.IsTerminal(int(os.Stdin.Fd())) {
		log.Println("Warning: paw-agent is meant to run as a background daemon.")
		log.Println("Running multiple instances is likely to lead to conflicts.")
		log.Println("Consider using the launchd or systemd services.")
	}
	sshListener, pawListener, err := listenBoth(sshSocketPath, pawSocketPath)
	if err != nil {
		_ = startupLock.Close()
		return nil, err
	}
	if err := startupLock.Close(); err != nil {
		_ = sshListener.Close()
		_ = pawListener.Close()
		return nil, fmt.Errorf("release agent startup lock: %w", err)
	}
	return &Server{
		agent:       a,
		sshListener: sshListener,
		pawListener: pawListener,
		connections: make(map[net.Conn]struct{}),
	}, nil
}

func listenBoth(sshSocketPath, pawSocketPath string) (net.Listener, net.Listener, error) {
	sshListener, err := listen(sshSocketPath)
	if err != nil {
		return nil, nil, fmt.Errorf("listen on SSH agent socket: %w; stop or restart the existing agent if its socket is active", err)
	}
	pawListener, err := listen(pawSocketPath)
	if err != nil {
		_ = sshListener.Close()
		return nil, nil, fmt.Errorf("listen on Paw control socket: %w; stop or restart the existing agent if its socket is active", err)
	}
	return sshListener, pawListener, nil
}

// Serve accepts SSH and Paw control connections until a listener fails.
func (s *Server) Serve() error {
	c := make(chan os.Signal, 1)
	done := make(chan struct{})
	signalDone := make(chan struct{})
	signal.Notify(c, syscall.SIGHUP)
	go func() {
		defer close(signalDone)
		for {
			select {
			case <-c:
				_ = s.agent.Close()
			case <-done:
				return
			}
		}
	}()

	serveErr := make(chan error, 2)
	var acceptLoops sync.WaitGroup
	acceptLoops.Add(2)
	go func() {
		defer acceptLoops.Done()
		s.serveListener(s.sshListener, false, serveErr)
	}()
	go func() {
		defer acceptLoops.Done()
		s.serveListener(s.pawListener, true, serveErr)
	}()
	err := <-serveErr
	// Cancel consent before closing sockets or waiting for synchronous handlers.
	// Agent.Close remains reusable for SIGHUP while Shutdown is permanent.
	_ = s.agent.Shutdown()
	_ = s.sshListener.Close()
	_ = s.pawListener.Close()
	close(done)
	signal.Stop(c)
	<-signalDone
	acceptLoops.Wait()
	s.closeConnections()
	s.handlers.Wait()
	// An in-flight SSH unlock may finish after the initial revocation.
	_ = s.agent.Close()
	return err
}

// serveListener accepts and tracks client connections until the listener fails.
func (s *Server) serveListener(listener net.Listener, control bool, serveErr chan<- error) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			type temporary interface {
				Temporary() bool
			}
			if err, ok := err.(temporary); ok && err.Temporary() {
				log.Println("Temporary Accept error, sleeping 1s:", err)
				time.Sleep(time.Second)
				continue
			}
			serveErr <- fmt.Errorf("accept agent connection: %w", err)
			return
		}
		var requester Requester
		if !control && s.agent.callbacks.UnlockVault != nil {
			// Snapshot before shutdown can close the tracked connection.
			// A go-winio pipe's Fd is valid only while the pipe stays open.
			requester = identifyRequester(conn)
		}
		s.connectionsMu.Lock()
		s.connections[conn] = struct{}{}
		s.connectionsMu.Unlock()
		s.handlers.Add(1)
		go func(conn net.Conn, control bool) {
			defer s.handlers.Done()
			defer s.untrackConnection(conn)
			if control {
				s.agent.serveConn(conn)
			} else {
				s.agent.serveSSHConn(conn, requester)
			}
		}(conn, control)
	}
}

// untrackConnection removes a connection after its handler exits.
func (s *Server) untrackConnection(conn net.Conn) {
	s.connectionsMu.Lock()
	delete(s.connections, conn)
	s.connectionsMu.Unlock()
}

// closeConnections copies the established client connections under lock, then
// closes each one.
func (s *Server) closeConnections() {
	s.connectionsMu.Lock()
	connections := make([]net.Conn, 0, len(s.connections))
	for conn := range s.connections {
		connections = append(connections, conn)
	}
	s.connectionsMu.Unlock()
	for _, conn := range connections {
		_ = conn.Close()
	}
}

// Run starts the agent and serves both sockets until a listener fails.
func Run(a *Agent, store *storage.FileStorage) error {
	server, err := Start(a, store)
	if err != nil {
		_ = a.Close()
		return err
	}
	return server.Serve()
}

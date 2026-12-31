// SPDX-FileCopyrightText: 2023-2025 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"net"
	"time"

	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/storage"
)

const (
	timeout = 100 * time.Millisecond
)

// handleConnection handles the connection returning the paw version
func handleConnection(conn net.Conn) {
	defer conn.Close()

	// Send service information to the client and exits
	_, err := conn.Write([]byte(paw.ServiceVersion() + "\n"))
	if err != nil {
		fmt.Println("Error writing server info:", err)
		return
	}
}

// HealthService starts a health service that listens on a random port.
// In the current implementation is used only to avoid starting multiple
// instances of the app.
func HealthService(store *storage.FileStorage) (net.Listener, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Println("could not start health service:", err)
		return nil, err
	}
	defer listener.Close()

	err = store.WriteHealthAddress(listener.Addr().String())
	if err != nil {
		log.Println("could not write health service lock file:", err)
		return nil, err
	}

	for {
		conn, err := listener.Accept()
		if err != nil {
			return listener, fmt.Errorf("health service: error accepting connection: %w", err)
		}
		go handleConnection(conn)
	}
}

// HealthServiceCheck checks if the health service is running.
func HealthServiceCheck(store *storage.FileStorage) bool {
	address, err := store.ReadHealthAddress()
	if err != nil {
		return false
	}
	conn, err := net.DialTimeout("tcp", address, timeout)
	if err != nil {
		return false
	}
	return healthServiceCheckConn(conn)
}

func healthServiceCheckConn(conn net.Conn) bool {
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().UTC().Add(timeout))
	buffer := make([]byte, len(paw.ServicePrefix))
	_, err := io.ReadFull(conn, buffer)
	if err != nil {
		return false
	}
	return bytes.Equal([]byte(paw.ServicePrefix), buffer)
}

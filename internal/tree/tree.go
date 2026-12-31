// SPDX-FileCopyrightText: 2022-2025 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

// Package tree formats directory trees for text output.
package tree

import (
	"fmt"
	"io"
	"strings"
	"unicode"
)

type Node struct {
	Value string
	Child []Node
}

// Fprint renders a tree to w.
func Fprint(w io.Writer, node Node) error {
	if _, err := fmt.Fprintln(w, safeText(node.Value)); err != nil {
		return err
	}
	return print(w, node.Child, "")
}

func print(w io.Writer, nodes []Node, prefix string) error {
	for i := 0; i < len(nodes); i++ {
		node := nodes[i]
		lastNode := i == len(nodes)-1

		nodePrefix := "├──"
		childPrefix := prefix + "│" + strings.Repeat(" ", 3)
		if lastNode {
			childPrefix = prefix + strings.Repeat(" ", 4)
			nodePrefix = "└──"
		}

		if _, err := fmt.Fprintf(w, "%s%s %s\n", prefix, nodePrefix, safeText(node.Value)); err != nil {
			return err
		}
		if err := print(w, node.Child, childPrefix); err != nil {
			return err
		}
	}
	return nil
}

func safeText(value string) string {
	var safe strings.Builder
	for _, r := range value {
		if unicode.IsControl(r) {
			fmt.Fprintf(&safe, "\\u%04x", r)
			continue
		}
		safe.WriteRune(r)
	}
	return safe.String()
}

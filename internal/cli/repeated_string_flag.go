// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package cli

import (
	"strings"

	urfave "github.com/urfave/cli/v3"
)

// repeatedStringFlag keeps each occurrence literal. StringSliceFlag splits on
// commas, which are valid in URLs; disabling that separator for the command
// would also change flags such as --tag.
type repeatedStringFlag = urfave.FlagBase[[]string, urfave.NoConfig, repeatedStringCreator]

// repeatedStringCreator gives FlagBase fresh value storage for each execution.
// GenericFlag would reuse its mutable default value across executions.
type repeatedStringCreator struct{}

// Create copies defaults into storage owned by this execution.
func (repeatedStringCreator) Create(initial []string, destination *[]string, _ urfave.NoConfig) urfave.Value {
	*destination = append([]string(nil), initial...)
	return &repeatedStringValues{values: destination}
}

func (repeatedStringCreator) ToString(values []string) string {
	return strings.Join(values, ",")
}

// repeatedStringValues stores each occurrence literally so URL commas stay intact.
type repeatedStringValues struct {
	values *[]string
}

func (values *repeatedStringValues) String() string {
	return strings.Join(*values.values, ",")
}

func (values *repeatedStringValues) Get() any {
	return *values.values
}

func (values *repeatedStringValues) Set(value string) error {
	*values.values = append(*values.values, value)
	return nil
}

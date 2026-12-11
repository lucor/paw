// SPDX-FileCopyrightText: 2022-2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package cli

import (
	"bytes"
	"context"
	"crypto"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	urfave "github.com/urfave/cli/v3"
	"go.lucor.dev/cxf"
	"golang.org/x/crypto/ssh"

	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/sshkey"
)

// EditCmd implements the command that edits an item in a vault.
type EditCmd struct {
	*command
	sessionID string
	itemPath
	field         string
	typeName      string
	remove        bool
	tag           string
	name          string
	sshKey        editSSHKeyOptions
	totpStdin     bool
	passwordStdin bool
	username      *string
	apiKey        apiKeyOptions
	creditCard    creditCardOptions
	wifi          wifiOptions
	input         io.Reader
}

// editSSHKeyOptions stores SSH key replacement flags.
type editSSHKeyOptions struct {
	importPath  string
	generateKey bool
	comment     *string
}

// newEditCommand constructs the item-edit command.
func newEditCommand(base *command) *urfave.Command {
	cmd := &EditCmd{command: base}
	c := &urfave.Command{
		Name:        "edit",
		Usage:       "Edit an item",
		ArgsUsage:   "VAULT/TYPE/ITEM",
		Description: vaultReferenceHelp + " Use --name to rename, --tag to associate a tag, or --remove with --field or --tag. SSH keys support --comment, --input and --generate-key. API keys support --key-stdin and API key field flags; Wi-Fi items support --passphrase-stdin and Wi-Fi field flags. --password-stdin and --totp-stdin read secrets from stdin.",
		Flags: []urfave.Flag{
			sessionFlag(),
			&urfave.StringFlag{Name: "comment", Usage: "Set or clear the comment"},
			&urfave.StringFlag{
				Name:  "field",
				Usage: "Set or remove a custom field using Field or Section/Field",
				Validator: func(field string) error {
					if field == "" {
						return fmt.Errorf("--field requires a field name")
					}
					return nil
				},
			},
			&urfave.StringFlag{
				Name:  "type",
				Usage: "Custom field UI type: text, hidden, multiline, hidden-multiline",
				Validator: func(typeName string) error {
					if typeName != "" && !validCustomFieldType(typeName) {
						return fmt.Errorf("unsupported custom field type %q", typeName)
					}
					return nil
				},
			},
			&urfave.BoolFlag{
				Name:  "remove",
				Usage: "Remove the selected custom field or tag association",
			},
			&urfave.StringFlag{
				Name:  "tag",
				Usage: "Associate a vault tag with this item",
				Validator: func(tag string) error {
					if strings.TrimSpace(tag) == "" {
						return fmt.Errorf("--tag requires a tag name")
					}
					return nil
				},
			},
			&urfave.StringFlag{
				Name:  "name",
				Usage: "Set the item title",
				Validator: func(name string) error {
					if err := model.ValidateItemTitle(name); err != nil {
						return fmt.Errorf("--name: %w", err)
					}
					return nil
				},
			},
			&urfave.StringFlag{
				Name:    "input",
				Aliases: []string{"i"},
				Usage:   "Import a replacement SSH key from FILE",
				Validator: func(path string) error {
					if path == "" {
						return fmt.Errorf("--input requires a file path")
					}
					return nil
				},
			},
			&urfave.BoolFlag{
				Name:  "generate-key",
				Usage: "Generate a replacement SSH key",
			},
			&urfave.BoolFlag{
				Name:  "totp-stdin",
				Usage: "Read a Base32 authenticator secret from stdin",
			},
			&urfave.StringFlag{Name: "username", Usage: "Set the username"},
			&urfave.BoolFlag{Name: "password-stdin", Usage: "Read the replacement password from stdin"},
			&urfave.BoolFlag{Name: "key-stdin", Usage: "Read the replacement API key from stdin"},
			&urfave.StringFlag{Name: "key-type", Usage: "Set the API key type"},
			&urfave.StringFlag{Name: "url", Usage: "Set the API endpoint URL"},
			&urfave.StringFlag{Name: "valid-from", Usage: "Set the valid-from date"},
			&urfave.StringFlag{Name: "expiry-date", Usage: "Set the expiry date"},
		},
		OnUsageError: onUsageError,
	}
	c.Flags = append(c.Flags, creditCardSpecificFlags()...)
	c.Flags = append(c.Flags, wifiFlags()...)
	c.Action = cmd.Run
	c.ArgValidator = completionArgValidator(cmd.Validate)
	c.ShellComplete = base.completeVaults(true)
	return c
}

// Validate checks the item path and edit flags.
func (cmd *EditCmd) Validate(ctx context.Context, c *urfave.Command) (context.Context, error) {
	if err := validateArgs(c, 1, 1); err != nil {
		return ctx, err
	}
	path, err := parseItemPath(c.Args().First(), itemPathOptions{fullPath: true})
	if err != nil {
		return ctx, err
	}
	field, typeName, tag, name, remove := c.String("field"), c.String("type"), strings.TrimSpace(c.String("tag")), c.String("name"), c.Bool("remove")
	if typeName != "" && field == "" {
		return ctx, invalidArgumentsError("--type requires --field")
	}
	if remove && typeName != "" {
		return ctx, invalidArgumentsError("--type cannot be combined with --remove")
	}
	if remove && field == "" && tag == "" {
		return ctx, invalidArgumentsError("--remove requires --field or --tag")
	}
	if field != "" && tag != "" && remove {
		return ctx, invalidArgumentsError("--remove cannot remove a field and tag in the same operation")
	}
	if name != "" && remove {
		return ctx, invalidArgumentsError("--name cannot be combined with --remove")
	}
	importPath := c.String("input")
	comment := optionalStringFlag(c, "comment")
	if comment != nil && path.itemType != model.SSHKeyItemType {
		return ctx, invalidArgumentsError("--comment is only supported for SSH key items")
	}
	if comment != nil && remove {
		return ctx, invalidArgumentsError("--comment cannot be combined with --remove")
	}
	if importPath != "" && path.itemType != model.SSHKeyItemType {
		return ctx, invalidArgumentsError("--input is only supported for SSH key items")
	}
	if importPath != "" && remove {
		return ctx, invalidArgumentsError("--input cannot be combined with --remove")
	}
	generateKey := c.Bool("generate-key")
	totpStdin := c.Bool("totp-stdin")
	passwordStdin := c.Bool("password-stdin")
	sessionID := c.String("session")
	apiKeyOptions := parseAPIKeyOptions(c)
	creditCardOptions := parseCreditCardOptions(c)
	wifiOptions := parseWiFiOptions(c)
	if wifiOptions.hidden != nil {
		if err := validateWiFiHiddenValue(*wifiOptions.hidden); err != nil {
			return ctx, invalidArgumentsError("--hidden: %w", err)
		}
	}
	if wifiOptions.passphraseStdin && sessionID == "" {
		return ctx, invalidArgumentsError("--passphrase-stdin requires an active vault session")
	}
	if wifiOptions.passphraseStdin && (field != "" && !remove || totpStdin || passwordStdin || apiKeyOptions.stdin || creditCardOptions.hasStdin()) {
		return ctx, invalidArgumentsError("--passphrase-stdin requires an active vault session and cannot be combined with other stdin consumers or custom field operations")
	}
	dateFlagsSupplied := apiKeyOptions.expiryDate != nil || apiKeyOptions.validFrom != nil
	username := optionalStringFlag(c, "username")
	if username != nil && path.itemType != model.LoginItemType && path.itemType != model.APIKeyItemType {
		return ctx, invalidArgumentsError("--username is only supported for login and API key items")
	}
	apiOnly := apiKeyOptions.stdin || apiKeyOptions.keyType != nil || apiKeyOptions.url != nil
	if apiOnly && path.itemType != model.APIKeyItemType {
		return ctx, invalidArgumentsError("API key flags are only supported for API key items")
	}
	if (creditCardOptions.numberStdin || creditCardOptions.verificationNumberStdin || creditCardOptions.pinStdin || creditCardOptions.fullName != nil || creditCardOptions.cardType != nil) && path.itemType != model.CreditCardItemType {
		return ctx, invalidArgumentsError("Credit Card flags are only supported for Credit Card items")
	}
	if !wifiOptions.isZero() && path.itemType != model.WiFiItemType {
		return ctx, invalidArgumentsError("Wi-Fi flags are only supported for Wi-Fi items")
	}
	if dateFlagsSupplied {
		switch path.itemType {
		case model.APIKeyItemType, model.CreditCardItemType:
		default:
			return ctx, invalidArgumentsError("--expiry-date and --valid-from are only supported for API key and Credit Card items")
		}
	}
	switch path.itemType {
	case model.APIKeyItemType:
		creditCardOptions.expiryDate = nil
		creditCardOptions.validFrom = nil
	case model.CreditCardItemType:
		apiKeyOptions.expiryDate = nil
		apiKeyOptions.validFrom = nil
	}
	if stdinSecretCount(creditCardOptions) > 1 {
		return ctx, invalidArgumentsError("Credit Card stdin flags are mutually exclusive")
	}
	if creditCardOptions.hasStdin() && sessionID == "" {
		return ctx, invalidArgumentsError("%s requires an active vault session", creditCardOptions.stdinFlag())
	}
	if creditCardOptions.hasStdin() && (field != "" && !remove || totpStdin || passwordStdin || apiKeyOptions.stdin) {
		return ctx, invalidArgumentsError("Credit Card stdin flags require an active vault session and cannot be combined with other stdin consumers or --field")
	}
	if apiKeyOptions.stdin && (field != "" && !remove || totpStdin || passwordStdin) {
		return ctx, invalidArgumentsError("--key-stdin cannot be combined with --field, --totp-stdin, or --password-stdin")
	}
	if apiKeyOptions.stdin && sessionID == "" {
		return ctx, invalidArgumentsError("--key-stdin requires an active vault session")
	}
	if passwordStdin && path.itemType != model.LoginItemType && path.itemType != model.PasswordItemType {
		return ctx, invalidArgumentsError("--password-stdin is only supported for login and password items")
	}
	if passwordStdin && totpStdin {
		return ctx, invalidArgumentsError("--password-stdin and --totp-stdin cannot be combined")
	}
	if passwordStdin && field != "" && !remove {
		return ctx, invalidArgumentsError("--password-stdin cannot be combined with --field")
	}
	if totpStdin && path.itemType != model.LoginItemType {
		return ctx, invalidArgumentsError("--totp-stdin is only supported for login items")
	}
	if totpStdin && (field != "" || remove) {
		return ctx, invalidArgumentsError("--totp-stdin cannot be combined with --field or --remove")
	}
	if generateKey && path.itemType != model.SSHKeyItemType {
		return ctx, invalidArgumentsError("--generate-key is only supported for SSH key items")
	}
	if generateKey && importPath != "" {
		return ctx, invalidArgumentsError("--generate-key cannot be combined with --input")
	}
	if generateKey && remove {
		return ctx, invalidArgumentsError("--generate-key cannot be combined with --remove")
	}
	cmd.itemPath = path
	cmd.sessionID = sessionID
	cmd.field = field
	cmd.typeName = typeName
	cmd.tag = tag
	cmd.name = name
	cmd.sshKey.importPath = importPath
	cmd.sshKey.generateKey = generateKey
	cmd.sshKey.comment = comment
	cmd.totpStdin = totpStdin
	cmd.passwordStdin = passwordStdin
	cmd.username = username
	cmd.apiKey = apiKeyOptions
	cmd.creditCard = creditCardOptions
	cmd.wifi = wifiOptions
	cmd.remove = remove
	if field != "" && !remove || totpStdin || passwordStdin || apiKeyOptions.stdin || creditCardOptions.hasStdin() || wifiOptions.passphraseStdin {
		cmd.input = c.Reader
	}
	return ctx, nil
}

// Run loads, updates, and stores a CXF item.
func (cmd *EditCmd) Run(ctx context.Context, _ *urfave.Command) error {
	s := cmd.storage
	appState, err := s.LoadAppState()
	if err != nil {
		return err
	}
	cmd.passwordSettings = &appState.Settings.Password
	var key *paw.Key
	if cmd.apiKey.stdin || cmd.creditCard.hasStdin() || cmd.wifi.passphraseStdin {
		info, resolveErr := cmd.resolveVaultInfo(cmd.vaultName)
		if resolveErr != nil {
			return resolveErr
		}
		cmd.vaultID = info.ID
		key, err = cmd.loadVaultKeyWithSession(info.ID, cmd.sessionID)
		if err != nil {
			return fmt.Errorf("could not use vault session: %w", err)
		}
	} else {
		key, err = cmd.loadVaultKey(cmd.vaultName, cmd.sessionID)
	}
	if err != nil {
		return err
	}
	vault, err := cmd.loadVault(key)
	if err != nil {
		return err
	}
	summary, err := vault.FindItem(cmd.itemName, cmd.itemType)
	if err != nil {
		return err
	}
	item, err := s.LoadItem(vault, summary.ID)
	if err != nil {
		return err
	}
	if cmd.name != "" {
		err = cmd.renameItem(item, vault, cmd.name)
	}
	if err == nil && cmd.username != nil && cmd.itemType == model.LoginItemType {
		err = cmd.editUsername(item, *cmd.username)
	}
	if err == nil && cmd.passwordStdin {
		err = cmd.editPasswordFromStdin(item)
	}
	if err == nil && cmd.itemType == model.APIKeyItemType && (cmd.username != nil || !cmd.apiKey.isZero()) {
		err = cmd.editAPIKeyFlags(item)
	}
	if err == nil && cmd.itemType == model.CreditCardItemType && !cmd.creditCard.isZero() {
		err = cmd.editCreditCardFlags(item)
	}
	if err == nil && cmd.itemType == model.WiFiItemType && !cmd.wifi.isZero() {
		err = cmd.editWiFiFlags(item)
	}
	if err == nil && (cmd.sshKey.importPath != "" || cmd.sshKey.generateKey) {
		err = cmd.replaceSSHKey(item)
	} else if err == nil && cmd.sshKey.comment != nil {
		err = cmd.setSSHKeyComment(item, *cmd.sshKey.comment)
	}
	if err == nil && cmd.totpStdin {
		err = cmd.editTOTPFromStdin(item)
	}
	if err == nil && (cmd.field != "" || cmd.tag != "") {
		err = cmd.editCustomAndTags(item)
	} else if err == nil && !cmd.hasScriptedEdits() && cmd.prompter.interactive {
		err = cmd.editInteractive(item, vault)
	} else if err == nil && !cmd.hasScriptedEdits() {
		err = cmd.editStandardFields(item)
	}
	if err != nil {
		return err
	}
	now := uint64(cmd.now().UTC().Unix())
	previous, err := s.LoadItem(vault, item.ID)
	if err != nil {
		return err
	}
	updated, changed, err := model.PrepareItemEdit(previous, item, now, now)
	if err != nil {
		return err
	}
	if !changed {
		return nil
	}
	if err := s.StoreItem(vault, updated); err != nil {
		return err
	}
	commentErr := cmd.reconcileSSHKeyComment(previous, updated, vault.Accounts[0].ID)
	agentRemovalErr := cmd.revokePreviousSSHKey(cmd.itemType, previous, updated, vault.Accounts[0].ID)
	var warningErr error
	if commentErr != nil {
		warningErr = cmd.Warnf("could not update SSH key comment in the agent: %v\n", commentErr)
	}
	if agentRemovalErr != nil {
		warningErr = cmd.Warnf("could not remove SSH key from the agent: %v\n", agentRemovalErr)
	}
	agentAddErr := cmd.registerSSHKey(cmd.itemType, cmd.sessionID, previous, updated, vault.Accounts[0].ID)
	if agentAddErr != nil {
		addWarningErr := cmd.Warnf("could not add SSH key to the agent: %v\n", agentAddErr)
		if warningErr == nil {
			warningErr = addWarningErr
		}
	}
	appState.Modified = time.Unix(int64(now), 0).UTC()
	if err := s.StoreAppState(appState); err != nil {
		return err
	}
	return warningErr
}

// reconcileSSHKeyComment updates the agent comment after a persisted SSH key comment change.
func (cmd *command) reconcileSSHKeyComment(previous, updated *model.Item, vaultID string) error {
	publicKey, comment, err := model.SSHKeyCommentChanged(previous, updated)
	if err != nil || publicKey == nil {
		return err
	}
	client, err := cmd.agentClient(cmd.storage.SocketPawPath())
	if err != nil {
		return err
	}
	err = client.UpdateSSHKeyComment(publicKey, comment, vaultID)
	_ = client.Close()
	return err
}

// revokePreviousSSHKey removes the prior agent identity when its key or setting changes.
func (cmd *command) revokePreviousSSHKey(itemType model.ItemType, previous, updated *model.Item, vaultID string) error {
	if itemType != model.SSHKeyItemType {
		return nil
	}
	previousCredential, err := previous.SSHKey()
	if err != nil {
		return err
	}
	_, previousPublicKey, err := model.ParseSSHKey(previousCredential)
	if err != nil {
		return err
	}
	updatedCredential, err := updated.SSHKey()
	if err != nil {
		return err
	}
	_, updatedPublicKey, err := model.ParseSSHKey(updatedCredential)
	if err != nil {
		return err
	}
	if bytes.Equal(previousPublicKey.Marshal(), updatedPublicKey.Marshal()) && (!previous.Metadata.AddToAgent || updated.Metadata.AddToAgent) {
		return nil
	}
	agentClient, err := cmd.agentClient(cmd.storage.SocketPawPath())
	if err != nil {
		return err
	}
	err = agentClient.RemoveSSHKey(previousPublicKey, vaultID)
	_ = agentClient.Close()
	return err
}

// registerSSHKey adds an enabled SSH key for the current CLI session when needed.
// A nil previous item means updated is newly created and has no prior agent key.
func (cmd *command) registerSSHKey(itemType model.ItemType, sessionID string, previous, updated *model.Item, vaultID string) error {
	if itemType != model.SSHKeyItemType || sessionID == "" || !updated.Metadata.AddToAgent {
		return nil
	}
	updatedCredential, err := updated.SSHKey()
	if err != nil {
		return err
	}
	privateKey, updatedPublicKey, err := model.ParseSSHKey(updatedCredential)
	if err != nil {
		return err
	}
	if previous != nil {
		previousCredential, err := previous.SSHKey()
		if err != nil {
			return err
		}
		_, previousPublicKey, err := model.ParseSSHKey(previousCredential)
		if err != nil {
			return err
		}
		if bytes.Equal(previousPublicKey.Marshal(), updatedPublicKey.Marshal()) && previous.Metadata.AddToAgent {
			return nil
		}
	}
	agentClient, err := cmd.agentClient(cmd.storage.SocketPawPath())
	if err != nil {
		return err
	}
	err = agentClient.AddSSHKey(privateKey, updatedCredential.KeyComment, vaultID, sessionID)
	_ = agentClient.Close()
	return err
}

// hasScriptedEdits reports whether flags requested an edit without prompts.
func (cmd *EditCmd) hasScriptedEdits() bool {
	return cmd.name != "" || cmd.username != nil || cmd.passwordStdin || !cmd.apiKey.isZero() || !cmd.creditCard.isZero() || !cmd.wifi.isZero() || !cmd.sshKey.isZero() || cmd.totpStdin || cmd.field != "" || cmd.tag != ""
}

// isZero reports whether no SSH-specific edit was requested.
func (options editSSHKeyOptions) isZero() bool {
	return options == (editSSHKeyOptions{})
}

// setSSHKeyComment updates the existing credential without replacing the key.
func (cmd *EditCmd) setSSHKeyComment(item *model.Item, comment string) error {
	credentials, err := model.DecodeCredentials(item.Credentials)
	if err != nil {
		return err
	}
	return item.SetSSHKeyComment(credentials.SSHKeyIndex, comment)
}

// renameItem updates the item title and records the change in its vault.
func (cmd *EditCmd) renameItem(item *model.Item, vault *model.Vault, name string) error {
	if err := model.ValidateItemTitle(name); err != nil {
		return err
	}
	if name == item.Title {
		return nil
	}
	if err := vault.ValidateItemTitleAvailable(name, cmd.itemType, item.ID); err != nil {
		return err
	}
	item.Title = name
	return nil
}

// editUsername replaces the username while preserving the other login fields.
func (cmd *EditCmd) editUsername(item *model.Item, username string) error {
	credential, index, err := item.BasicAuth()
	if err != nil {
		return err
	}
	if index < 0 {
		return fmt.Errorf("basic-auth credential is missing")
	}
	credential.Username = model.UpdateEditableField(username, credential.Username, cxf.FieldTypeString)
	return item.SetBasicAuth(index, credential)
}

// editPasswordFromStdin replaces the password with one secret read from stdin.
func (cmd *EditCmd) editPasswordFromStdin(item *model.Item) error {
	secret, err := readAddSecret(cmd.input)
	if err != nil {
		return fmt.Errorf("read password from stdin: %w", err)
	}
	credential, index, err := item.BasicAuth()
	if err != nil {
		return err
	}
	field, err := model.PasswordField(secret, model.PasswordSettingsFromField(credential.Password), credential.Password)
	if err != nil {
		return err
	}
	credential.Password = field
	return item.SetBasicAuth(index, credential)
}

// replaceSSHKey imports or generates a replacement SSH key.
func (cmd *EditCmd) replaceSSHKey(item *model.Item) error {
	credentials, err := model.DecodeCredentials(item.Credentials)
	if err != nil {
		return err
	}
	if credentials.SSHKey == nil {
		return fmt.Errorf("SSH key credential is missing")
	}
	comment := credentials.SSHKey.KeyComment
	if cmd.sshKey.comment != nil {
		comment = *cmd.sshKey.comment
		if err := model.ValidateSSHKeyComment(comment); err != nil {
			return err
		}
	}
	var passphrase string
	var privateKey crypto.PrivateKey
	var publicKey ssh.PublicKey
	if cmd.sshKey.generateKey {
		generated, err := cmd.generateSSHKey()
		if err != nil {
			return err
		}
		parsed, err := sshkey.ParseKey([]byte(generated.PrivateKey))
		if err != nil {
			return err
		}
		privateKey, publicKey = parsed.PrivateKey(), parsed.PublicKey()
	} else {
		data, err := cmd.readFile(cmd.sshKey.importPath)
		if err != nil {
			return fmt.Errorf("cannot read SSH key file: %w", err)
		}
		parsed, err := sshkey.ParseKey(data)
		if err != nil {
			if _, ok := err.(*ssh.PassphraseMissingError); !ok {
				return err
			}
			passphrase, err = cmd.prompter.askPassword("Private key is password protected")
			if err != nil {
				return err
			}
			parsed, err = sshkey.ParseKeyWithPassphrase(data, []byte(passphrase))
			if err != nil {
				return err
			}
		}
		privateKey, publicKey = parsed.PrivateKey(), parsed.PublicKey()
	}
	credential, err := model.EncodeSSHKey(privateKey, publicKey.Type(), comment)
	if err != nil {
		return err
	}
	if err := item.ReplaceSSHKey(credentials.SSHKeyIndex, credential); err != nil {
		return err
	}
	auth, authIndex, err := item.BasicAuth()
	if err != nil {
		return err
	}
	auth.Password, err = model.PasswordField(passphrase, model.PasswordSettingsFromField(auth.Password), auth.Password)
	if err != nil {
		return err
	}
	if err := item.SetBasicAuth(authIndex, auth); err != nil {
		return err
	}
	if cmd.prompter.interactive {
		addToAgent, err := cmd.prompter.askYesNo("Add to SSH agent", item.Metadata.AddToAgent)
		if err != nil {
			return err
		}
		item.Metadata.AddToAgent = addToAgent
	}
	_, err = fmt.Fprintf(cmd.errOut, "Replacement key fingerprint: %s\n", ssh.FingerprintSHA256(publicKey))
	return err
}

// editInteractive prompts for changes to the item's standard fields.
func (cmd *EditCmd) editInteractive(item *model.Item, vault *model.Vault) error {
	for {
		choice, err := cmd.prompter.selectOption("Edit "+item.Title, "Standard fields", "Custom fields", "Tags", "Save and exit")
		if err != nil {
			return err
		}
		var editErr error
		switch choice {
		case "Standard fields":
			name, err := cmd.prompter.askWithDefault("Name", item.Title)
			if err != nil {
				return err
			}
			if err := cmd.renameItem(item, vault, name); err != nil {
				return err
			}
			editErr = cmd.editStandardFields(item)
		case "Custom fields":
			editErr = cmd.editCustomInteractive(item)
		case "Tags":
			editErr = cmd.editTagsInteractive(item, vault)
		case "Save and exit":
			return nil
		}
		if editErr != nil {
			return editErr
		}
	}
}

// editStandardFields dispatches to the editor for the item's standard fields.
func (cmd *EditCmd) editStandardFields(item *model.Item) error {
	switch cmd.itemType {
	case model.LoginItemType:
		return cmd.editLogin(item)
	case model.PasswordItemType:
		return cmd.editPassword(item)
	case model.NoteItemType:
		return cmd.editNote(item)
	case model.SSHKeyItemType:
		return cmd.editSSHKey(item)
	case model.APIKeyItemType:
		return cmd.editAPIKey(item)
	case model.CreditCardItemType:
		return cmd.editCreditCard(item)
	case model.WiFiItemType:
		return cmd.editWiFi(item)
	default:
		return fmt.Errorf("unsupported item type: %q", cmd.itemType)
	}
}

// editTagsInteractive prompts the user to toggle item tags.
func (cmd *EditCmd) editTagsInteractive(item *model.Item, vault *model.Vault) error {
	tags := vaultTagNames(vault)
	if len(tags) > 0 {
		if _, err := fmt.Fprintf(cmd.errOut, "Vault tags: %s\n", safeTerminalText(strings.Join(tags, ", "))); err != nil {
			return err
		}
	}
	for {
		value, err := cmd.prompter.ask("Tag name to toggle (empty to finish)")
		if err != nil || value == "" {
			return err
		}
		value = strings.TrimSpace(value)
		if value == "" {
			return nil
		}
		if slices.Contains(item.Tags, value) {
			item.Tags = slices.DeleteFunc(item.Tags, func(tag string) bool { return tag == value })
		} else {
			item.Tags = append(item.Tags, value)
		}
	}
}

// editCustomInteractive prompts for custom field changes.
func (cmd *EditCmd) editCustomInteractive(item *model.Item) error {
	for {
		groups, err := item.CustomFields()
		if err != nil {
			return err
		}
		choice, err := cmd.prompter.selectOption("Custom fields", "Add field", "Edit value", "Rename field", "Change UI type", "Move field", "Remove field", "Manage sections", "Done")
		if err != nil {
			return err
		}
		switch choice {
		case "Add field":
			field, err := cmd.readCustomField(false, cxf.EditableField{})
			if err != nil {
				return err
			}
			if strings.TrimSpace(field.Label) == "" {
				return fmt.Errorf("field name cannot be empty")
			}
			section, err := cmd.prompter.ask("Section (leave empty for none)")
			if err != nil {
				return err
			}
			if err := appendField(item, section, field); err != nil {
				return err
			}
		case "Edit value", "Rename field", "Change UI type", "Move field", "Remove field":
			groupIndex, fieldIndex, ok, err := cmd.chooseCustomField(groups)
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
			group := groups[groupIndex]
			field := group.Credential.Fields[fieldIndex]
			switch choice {
			case "Edit value":
				updated, err := cmd.readCustomField(true, field)
				if err != nil {
					return err
				}
				group.Credential.Fields[fieldIndex] = updated
			case "Rename field":
				label, err := cmd.prompter.ask("New field name")
				if err != nil {
					return err
				}
				if strings.TrimSpace(label) == "" {
					return fmt.Errorf("field name cannot be empty")
				}
				group.Credential.Fields[fieldIndex].Label = label
			case "Change UI type":
				kind, err := cmd.prompter.selectOption("Type", "text", "hidden", "multiline", "hidden-multiline")
				if err != nil {
					return err
				}
				if !validCustomFieldType(kind) {
					return fmt.Errorf("unsupported custom field type %q", kind)
				}
				group.Credential.Fields[fieldIndex].FieldType = cxf.FieldTypeString
				if kind == "hidden" || kind == "hidden-multiline" {
					group.Credential.Fields[fieldIndex].FieldType = cxf.FieldTypeConcealedString
				}
			case "Move field":
				section, err := cmd.prompter.ask("Destination section (empty for no section)")
				if err != nil {
					return err
				}
				if section == group.Credential.Label {
					continue
				}
				if err := item.MoveCustomField(group.Index, fieldIndex, section); err != nil {
					return err
				}
				continue
			case "Remove field":
				ok, err := cmd.prompter.askYesNo("Remove this field and its value?", false)
				if err != nil {
					return err
				}
				if !ok {
					continue
				}
				if err := removeCustomField(item, group, fieldIndex); err != nil {
					return err
				}
				continue
			}
			if err := replaceCustomGroup(item, group); err != nil {
				return err
			}
		case "Manage sections":
			if err := cmd.manageSections(item); err != nil {
				return err
			}
		case "Done":
			return nil
		}
	}
}

// chooseCustomField prompts for a field and returns its group and field indexes.
func (cmd *EditCmd) chooseCustomField(groups []model.CustomFieldsGroup) (int, int, bool, error) {
	var count int
	for _, group := range groups {
		count += len(group.Credential.Fields)
	}
	if count == 0 {
		if _, err := fmt.Fprintln(cmd.errOut, "No custom fields to select"); err != nil {
			return 0, 0, false, err
		}
		return 0, 0, false, nil
	}
	labels := make([]string, 0, count)
	values := make([]string, 0, count)
	for gi, group := range groups {
		for fi, field := range group.Credential.Fields {
			label := safeTerminalText(field.Label) + " (" + customFieldType(field) + ")"
			if group.Credential.Label != "" {
				label = safeTerminalText(group.Credential.Label) + "/" + label
			}
			labels = append(labels, label)
			values = append(values, fmt.Sprintf("%d:%d", gi, fi))
		}
	}
	value, err := cmd.prompter.selectOptionValue("Field", labels, values)
	if err != nil {
		return 0, 0, false, err
	}
	var groupIndex, fieldIndex int
	if _, err := fmt.Sscanf(value, "%d:%d", &groupIndex, &fieldIndex); err != nil {
		return 0, 0, false, fmt.Errorf("invalid custom field selection: %w", err)
	}
	return groupIndex, fieldIndex, true, nil
}

// replaceCustomGroup stores the updated fields for one custom field group.
func replaceCustomGroup(item *model.Item, group model.CustomFieldsGroup) error {
	original := make([]int, len(group.Credential.Fields))
	for index := range original {
		original[index] = index
	}
	return item.ReplaceCustomFields(group.Index, group.Credential, original)
}

// removeCustomField removes a field from its group while preserving other fields.
func removeCustomField(item *model.Item, group model.CustomFieldsGroup, fieldIndex int) error {
	group.Credential.Fields = append(group.Credential.Fields[:fieldIndex], group.Credential.Fields[fieldIndex+1:]...)
	original := make([]int, len(group.Credential.Fields))
	for index := range original {
		original[index] = index
		if index >= fieldIndex {
			original[index]++
		}
	}
	return item.ReplaceCustomFields(group.Index, group.Credential, original)
}

// manageSections prompts for custom field section changes.
func (cmd *EditCmd) manageSections(item *model.Item) error {
	groups, err := item.CustomFields()
	if err != nil {
		return err
	}
	var sections []model.CustomFieldsGroup
	for _, group := range groups {
		if group.Credential.Label != "" {
			sections = append(sections, group)
		}
	}
	choice, err := cmd.prompter.selectOption("Sections", "Add section", "Rename section", "Remove section", "Done")
	if err != nil {
		return err
	}
	switch choice {
	case "Add section":
		name, err := cmd.prompter.ask("Section name")
		if err != nil {
			return err
		}
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("section name cannot be empty")
		}
		return item.AppendCustomFields(cxf.CustomFields{Type: cxf.CredentialTypeCustomFields, Label: name, Fields: []cxf.EditableField{}})
	case "Rename section", "Remove section":
		if len(sections) == 0 {
			_, err := fmt.Fprintln(cmd.errOut, "No sections to select")
			return err
		}
		labels := make([]string, 0, len(sections))
		values := make([]string, 0, len(sections))
		for index, section := range sections {
			labels = append(labels, fmt.Sprintf("%s (%d fields)", safeTerminalText(section.Credential.Label), len(section.Credential.Fields)))
			values = append(values, fmt.Sprint(index))
		}
		value, err := cmd.prompter.selectOptionValue("Section", labels, values)
		if err != nil {
			return err
		}
		var index int
		if _, err := fmt.Sscan(value, &index); err != nil || index < 0 || index >= len(sections) {
			return fmt.Errorf("invalid section selection")
		}
		section := sections[index]
		if choice == "Rename section" {
			name, err := cmd.prompter.ask("New section name")
			if err != nil {
				return err
			}
			if strings.TrimSpace(name) == "" {
				return fmt.Errorf("section name cannot be empty")
			}
			section.Credential.Label = name
			return replaceCustomGroup(item, section)
		}
		ok, err := cmd.prompter.askYesNo(fmt.Sprintf("Remove section %q and move its %d fields to the unsectioned fields?", safeTerminalText(section.Credential.Label), len(section.Credential.Fields)), false)
		if err != nil || !ok {
			return err
		}
		for range section.Credential.Fields {
			if err := item.MoveCustomField(section.Index, 0, ""); err != nil {
				return err
			}
		}
		return item.RemoveCustomFields(section.Index)
	case "Done":
		return nil
	}
	return nil
}

// editCustomAndTags applies the requested field or tag change from flags and stdin.
func (cmd *EditCmd) editCustomAndTags(item *model.Item) error {
	applyTag := func() {
		if cmd.tag == "" {
			return
		}
		if cmd.remove {
			item.Tags = slices.DeleteFunc(item.Tags, func(tag string) bool { return tag == cmd.tag })
		} else if !slices.Contains(item.Tags, cmd.tag) {
			item.Tags = append(item.Tags, cmd.tag)
		}
	}
	if cmd.field == "" {
		applyTag()
		return nil
	}
	section, label := splitFieldPath(cmd.field)
	groups, err := item.CustomFields()
	if err != nil {
		return err
	}
	groupIndex, fieldIndex := -1, -1
	for gi, group := range groups {
		if strings.Contains(cmd.field, "/") && group.Credential.Label != section {
			continue
		}
		for fi, field := range group.Credential.Fields {
			if strings.EqualFold(field.Label, label) {
				if fieldIndex >= 0 {
					return fmt.Errorf("field %q is ambiguous", cmd.field)
				}
				groupIndex, fieldIndex = gi, fi
			}
		}
	}
	if cmd.remove {
		if fieldIndex < 0 {
			return fmt.Errorf("field %q was not found", cmd.field)
		}
		group := groups[groupIndex]
		err := removeCustomField(item, group, fieldIndex)
		if err == nil {
			applyTag()
		}
		return err
	}
	if cmd.typeName != "" && !validCustomFieldType(cmd.typeName) {
		return fmt.Errorf("unsupported custom field type %q", cmd.typeName)
	}
	if cmd.input == nil {
		return fmt.Errorf("custom field value stdin is unavailable")
	}
	value, err := io.ReadAll(cmd.input)
	if err != nil {
		return fmt.Errorf("cannot read custom field value: %w", err)
	}
	fieldType := cxf.FieldTypeString
	if cmd.typeName != "" {
		switch cmd.typeName {
		case "text", "multiline":
			fieldType = cxf.FieldTypeString
		case "hidden", "hidden-multiline":
			fieldType = cxf.FieldTypeConcealedString
		default:
			return fmt.Errorf("unsupported custom field type %q", cmd.typeName)
		}
	}
	if fieldIndex >= 0 {
		group := groups[groupIndex]
		field := &group.Credential.Fields[fieldIndex]
		field.Value = string(value)
		if cmd.typeName != "" {
			field.FieldType = fieldType
		}
		original := make([]int, len(group.Credential.Fields))
		for i := range original {
			original[i] = i
		}
		err := item.ReplaceCustomFields(group.Index, group.Credential, original)
		if err == nil {
			applyTag()
		}
		return err
	}
	if section == "" && strings.Contains(cmd.field, "/") {
		return fmt.Errorf("invalid custom field selector %q", cmd.field)
	}
	field := cxf.EditableField{FieldType: fieldType, Value: string(value), Label: label}
	err = appendField(item, section, field)
	if err == nil {
		applyTag()
	}
	return err
}

// validCustomFieldType reports whether value names a supported custom field type.
func validCustomFieldType(value string) bool {
	switch value {
	case "text", "hidden", "multiline", "hidden-multiline":
		return true
	default:
		return false
	}
}

// splitFieldPath separates an optional section from a custom field name.
func splitFieldPath(value string) (string, string) {
	section, field, ok := strings.Cut(value, "/")
	if !ok {
		return "", value
	}
	return section, field
}

// editLogin prompts for the fields stored in a CXF Login item.
func (cmd *EditCmd) editLogin(item *model.Item) error {
	if item.Scope == nil {
		item.Scope = &cxf.CredentialScope{URLs: []string{}, AndroidApps: []cxf.AndroidAppID{}}
	}
	url := ""
	if len(item.Scope.URLs) > 0 {
		url = item.Scope.URLs[0]
	}
	url, err := cmd.prompter.askWithDefault("URL", url)
	if err != nil {
		return err
	}
	parsed, err := model.ParseLoginWebsite(url)
	if err != nil {
		return err
	}
	url = parsed.String()
	if len(item.Scope.URLs) == 0 {
		item.Scope.URLs = []string{url}
	} else {
		item.Scope.URLs[0] = url
	}
	credential, index, err := item.BasicAuth()
	if err != nil {
		return err
	}
	username := usernameValue(credential)
	username, err = cmd.prompter.askWithDefault("Username", username)
	if err != nil {
		return err
	}
	changePassword := true
	if cmd.prompter.interactive {
		changePassword, err = cmd.prompter.askYesNo("Change password?", false)
		if err != nil {
			return err
		}
	}
	credential.Username = model.UpdateEditableField(username, credential.Username, cxf.FieldTypeString)
	if changePassword {
		password, err := cmd.generatePassword(model.PasswordSettingsFromField(credential.Password).Mode)
		if err != nil {
			return err
		}
		credential.Password, err = model.PasswordField(password.Value, model.PasswordSettings{Mode: password.Mode, Length: password.Length, Format: password.Format}, credential.Password)
		if err != nil {
			return err
		}
	}
	if err := item.SetBasicAuth(index, credential); err != nil {
		return err
	}
	if err := cmd.editNote(item); err != nil {
		return err
	}
	if cmd.prompter.interactive {
		return cmd.editTOTP(item)
	}
	return nil
}

// editTOTP prompts for changes to the item's authenticator credential.
func (cmd *EditCmd) editTOTP(item *model.Item) error {
	credentials, err := model.DecodeCredentials(item.Credentials)
	if err != nil {
		return err
	}
	totp := cxf.TOTP{}
	if credentials.TOTP != nil {
		totp = *credentials.TOTP
		change, err := cmd.prompter.askYesNo("Change authenticator secret?", false)
		if err != nil {
			return err
		}
		if change {
			secret, err := cmd.prompter.askPassword("Authenticator secret (:clear removes it)")
			if err != nil {
				return err
			}
			if secret == ":clear" {
				item.Credentials = append(item.Credentials[:credentials.TOTPIndex], item.Credentials[credentials.TOTPIndex+1:]...)
				return nil
			}
			if secret != "" {
				totp.Secret = model.NormalizeTOTPSecret(secret)
			}
		}
	} else {
		add, err := cmd.prompter.askYesNo("Add authenticator secret?", false)
		if err != nil || !add {
			return err
		}
		secret, err := cmd.prompter.askPassword("Authenticator secret")
		if err != nil {
			return err
		}
		if secret == "" {
			return nil
		}
		totp = cxf.TOTP{
			Type:      cxf.CredentialTypeTOTP,
			Secret:    model.NormalizeTOTPSecret(secret),
			Algorithm: strings.ToLower(string(paw.TOTPHashDefault)),
			Period:    uint16(paw.TOTPIntervalDefault),
			Digits:    uint16(paw.TOTPDigitsDefault),
		}
	}
	if err := configureTOTP(cmd.prompter, &totp); err != nil {
		return err
	}
	if err := totp.Validate(); err != nil {
		return fmt.Errorf("invalid authenticator secret: %w", err)
	}
	return item.SetTOTP(credentials.TOTPIndex, totp)
}

// editTOTPFromStdin replaces or adds an authenticator using one Base32 secret.
func (cmd *EditCmd) editTOTPFromStdin(item *model.Item) error {
	secret, err := readAddSecret(cmd.input)
	if err != nil {
		return fmt.Errorf("read authenticator from stdin: %w", err)
	}
	credential, err := parseAddTOTP(secret)
	if err != nil {
		return err
	}
	current, err := model.DecodeCredentials(item.Credentials)
	if err != nil {
		return err
	}
	if current.TOTP != nil {
		credential.Issuer = current.TOTP.Issuer
		credential.Username = current.TOTP.Username
	}
	return item.SetTOTP(current.TOTPIndex, credential)
}

// configureTOTP prompts for optional authenticator settings.
func configureTOTP(prompter *prompter, credential *cxf.TOTP) error {
	change, err := prompter.askYesNo("Change authenticator settings?", false)
	if err != nil || !change {
		return err
	}
	algorithmPrompt := fmt.Sprintf("Algorithm (%s, %s, %s)", paw.SHA1, paw.SHA256, paw.SHA512)
	algorithm, err := prompter.askWithDefault(algorithmPrompt, strings.ToUpper(credential.Algorithm))
	if err != nil {
		return err
	}
	algorithm = strings.ToUpper(strings.TrimSpace(algorithm))
	switch algorithm {
	case string(paw.SHA1), string(paw.SHA256), string(paw.SHA512):
		credential.Algorithm = strings.ToLower(algorithm)
	default:
		return fmt.Errorf("unsupported authenticator algorithm %q", algorithm)
	}
	digitPrompt := fmt.Sprintf("Digits (%d-%d)", paw.TOTPDigitsMinimum, paw.TOTPDigitsMaximum)
	digits, err := prompter.askWithDefault(digitPrompt, strconv.Itoa(int(credential.Digits)))
	if err != nil {
		return err
	}
	digitCount, err := strconv.Atoi(digits)
	if err != nil || digitCount < paw.TOTPDigitsMinimum || digitCount > paw.TOTPDigitsMaximum {
		return fmt.Errorf("authenticator digits must be between %d and %d", paw.TOTPDigitsMinimum, paw.TOTPDigitsMaximum)
	}
	credential.Digits = uint16(digitCount)
	intervalPrompt := fmt.Sprintf("Interval in seconds (%d-%d)", paw.TOTPIntervalMinimum, paw.TOTPIntervalMaximum)
	period, err := prompter.askWithDefault(intervalPrompt, strconv.Itoa(int(credential.Period)))
	if err != nil {
		return err
	}
	interval, err := strconv.Atoi(period)
	if err != nil || interval < paw.TOTPIntervalMinimum || interval > paw.TOTPIntervalMaximum {
		return fmt.Errorf("authenticator interval must be between %d and %d seconds", paw.TOTPIntervalMinimum, paw.TOTPIntervalMaximum)
	}
	credential.Period = uint16(interval)
	return nil
}

// editPassword prompts for a replacement password.
func (cmd *EditCmd) editPassword(item *model.Item) error {
	credential, index, err := item.BasicAuth()
	if err != nil {
		return err
	}
	if cmd.prompter.interactive {
		change, err := cmd.prompter.askYesNo("Change password?", false)
		if err != nil || !change {
			return err
		}
	}
	password, err := cmd.generatePassword(model.PasswordSettingsFromField(credential.Password).Mode)
	if err != nil {
		return err
	}
	credential.Password, err = model.PasswordField(password.Value, model.PasswordSettings{Mode: password.Mode, Length: password.Length, Format: password.Format}, credential.Password)
	if err != nil {
		return err
	}
	return item.SetBasicAuth(index, credential)
}

// editNote prompts for replacement note content.
func (cmd *EditCmd) editNote(item *model.Item) error {
	note, index, err := item.Note()
	if err != nil {
		return err
	}
	var value string
	if cmd.prompter.interactive {
		change, err := cmd.prompter.askYesNo("Change note?", false)
		if err != nil || !change {
			return err
		}
		value, err = cmd.prompter.editMultiline("Note", note.Content.Value)
		if err != nil {
			return err
		}
	} else {
		value, err = cmd.prompter.askWithDefault("Note", note.Content.Value)
		if err != nil {
			return err
		}
	}
	if index < 0 && value == "" && item.Metadata.Type == model.LoginItemType {
		return nil
	}
	if index >= 0 && value == note.Content.Value {
		return nil
	}
	note.Type = cxf.CredentialTypeNote
	if index < 0 {
		note.Content.FieldType = cxf.FieldTypeString
	}
	note.Content.Value = value
	return item.SetNote(index, note)
}

// editSSHKey updates whether the SSH key should be added to the agent.
func (cmd *EditCmd) editSSHKey(item *model.Item) error {
	addToAgent, err := cmd.prompter.askYesNo("Add to agent", item.Metadata.AddToAgent)
	if err != nil {
		return err
	}
	item.Metadata.AddToAgent = addToAgent
	if cmd.prompter.interactive {
		changeComment, err := cmd.prompter.askYesNo("Change comment?", false)
		if err != nil {
			return err
		}
		if changeComment {
			comment, err := cmd.prompter.askInput("New comment (empty clears it)", "", model.ValidateSSHKeyComment)
			if err != nil {
				return err
			}
			if err := cmd.setSSHKeyComment(item, comment); err != nil {
				return err
			}
		}
	}
	changePassphrase, err := cmd.prompter.askYesNo("Change key passphrase?", false)
	if err != nil || !changePassphrase {
		return err
	}
	passphrase, err := cmd.prompter.askPassword("New key passphrase (empty removes it)")
	if err != nil {
		return err
	}
	credential, index, err := item.BasicAuth()
	if err != nil {
		return err
	}
	credential.Password, err = model.PasswordField(passphrase, model.PasswordSettingsFromField(credential.Password), credential.Password)
	if err != nil {
		return err
	}
	return item.SetBasicAuth(index, credential)
}

// generatePassword prompts for a password using the supported generators.
func (cmd *EditCmd) generatePassword(defaultMode paw.PasswordMode) (*paw.PasswordSpec, error) {
	return (&PwGenCmd{command: cmd.command}).Pwgen([]paw.PasswordMode{paw.CustomPassword, paw.RandomPassword, paw.PassphrasePassword, paw.PinPassword}, defaultMode)
}

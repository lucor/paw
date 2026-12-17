package model

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"go.lucor.dev/cxf"
)

const itemExtensionName = "paw.pm/item"

// ValidateItemTitle checks a title supplied when creating or renaming an item.
func ValidateItemTitle(title string) error {
	if strings.TrimSpace(title) == "" {
		return fmt.Errorf("title is required")
	}
	if !utf8.ValidString(title) {
		return fmt.Errorf("title must be valid UTF-8")
	}
	return nil
}

// ItemTypeOf reads Paw's item category from a CXF summary extension.
func ItemTypeOf(item *cxf.Item) (ItemType, error) {
	metadata, err := summaryItemMetadata(item)
	return metadata.Type, err
}

func summaryItemMetadata(item *cxf.Item) (ItemMetadata, error) {
	raw, err := summaryItemExtension(item)
	if err != nil {
		return ItemMetadata{}, err
	}
	return decodeItemExtension(raw)
}

func summaryItemExtension(item *cxf.Item) (jsontext.Value, error) {
	if item == nil {
		return nil, fmt.Errorf("item summary is nil")
	}
	index, raw, err := findItemExtension(item.Extensions)
	if err != nil {
		return nil, err
	}
	if index < 0 {
		return nil, fmt.Errorf("missing Paw item metadata")
	}
	return raw, nil
}

// TOTPStatus describes what a summary says about a login's TOTP.
type TOTPStatus uint8

const (
	// TOTPAbsent means the item has no TOTP or is not a login.
	TOTPAbsent TOTPStatus = iota
	// TOTPPresent means the login summary says it has a TOTP.
	TOTPPresent
	// TOTPUnknown means the login summary has no TOTP flag yet.
	TOTPUnknown
)

// LoginTOTPStatus reads the TOTP status from a summary.
func LoginTOTPStatus(summary *cxf.Item) (TOTPStatus, error) {
	raw, err := summaryItemExtension(summary)
	if err != nil {
		return TOTPAbsent, err
	}
	var status struct {
		Type    *ItemType `json:"type"`
		HasTOTP *bool     `json:"hasTOTP"`
	}
	if err := json.Unmarshal(raw, &status); err != nil {
		return TOTPAbsent, fmt.Errorf("invalid login TOTP status")
	}
	if status.Type == nil || !validItemType(*status.Type) {
		return TOTPAbsent, fmt.Errorf("invalid Paw item metadata")
	}
	if *status.Type != LoginItemType {
		return TOTPAbsent, nil
	}
	if status.HasTOTP == nil {
		return TOTPUnknown, nil
	}
	if *status.HasTOTP {
		return TOTPPresent, nil
	}
	return TOTPAbsent, nil
}

// SetSummaryTOTP records the derived TOTP status without replacing other metadata.
func SetSummaryTOTP(summary *cxf.Item, present bool) error {
	index, raw, err := findItemExtension(summary.Extensions)
	if err != nil {
		return err
	}
	if index < 0 {
		return fmt.Errorf("missing Paw item metadata")
	}
	var fields map[string]jsontext.Value
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	fields["hasTOTP"] = jsontext.Value("false")
	if present {
		fields["hasTOTP"] = jsontext.Value("true")
	}
	encoded, err := json.Marshal(fields, json.Deterministic(true))
	if err != nil {
		return err
	}
	summary.Extensions = slices.Clone(summary.Extensions)
	summary.Extensions[index] = encoded
	return nil
}

// Item combines a CXF item with Paw-specific metadata.
// Pass *Item to encoding/json, including items held in maps and other containers.
type Item struct {
	cxf.Item
	// Metadata contains Paw item data stored in its extension.
	Metadata ItemMetadata `json:"-"`
}

// ItemMetadata holds fields Paw stores in the item extension.
type ItemMetadata struct {
	// Type identifies the item's Paw category.
	Type ItemType
	// Favicon is the optional icon shown for the item.
	Favicon *Favicon
	// AddToAgent records whether the SSH key should be loaded into the agent.
	AddToAgent bool
}

// Summary returns the CXF item stored in the vault account for this item.
func (item *Item) Summary() (*cxf.Item, error) {
	if err := item.Validate(); err != nil {
		return nil, err
	}
	extension, err := encodeItemExtension(nil, item.Metadata)
	if err != nil {
		return nil, fmt.Errorf("cannot encode item summary metadata: %w", err)
	}
	var creationAt, modifiedAt *uint64
	if item.CreationAt != nil {
		value := *item.CreationAt
		creationAt = &value
	}
	if item.ModifiedAt != nil {
		value := *item.ModifiedAt
		modifiedAt = &value
	}

	var scope *cxf.CredentialScope
	if item.Scope != nil {
		value := *item.Scope
		value.URLs = append([]string{}, item.Scope.URLs...)
		value.AndroidApps = append([]cxf.AndroidAppID{}, item.Scope.AndroidApps...)
		scope = &value
	}

	summary := &cxf.Item{
		ID:          item.ID,
		CreationAt:  creationAt,
		ModifiedAt:  modifiedAt,
		Title:       item.Title,
		Scope:       scope,
		Tags:        append([]string(nil), item.Tags...),
		Credentials: []jsontext.Value{},
		Extensions:  []jsontext.Value{extension},
	}
	if item.Metadata.Type == LoginItemType {
		var seenBasicAuth, hasTOTP bool
		for _, raw := range item.Credentials {
			kind, err := cxf.CredentialTypeOf(raw)
			if err != nil {
				return nil, err
			}
			switch kind {
			case cxf.CredentialTypeBasicAuth:
				if seenBasicAuth {
					continue
				}
				seenBasicAuth = true
				var credential struct {
					Username struct {
						Value string `json:"value"`
					} `json:"username"`
				}
				if err := json.Unmarshal(raw, &credential); err != nil {
					return nil, err
				}
				// Login lists and search use the username. The original CXF
				// subtitle remains independent metadata on the complete item.
				if credential.Username.Value != "" {
					summary.Subtitle = &credential.Username.Value
				}
			case cxf.CredentialTypeTOTP:
				hasTOTP = true
			}
		}
		if err := SetSummaryTOTP(summary, hasTOTP); err != nil {
			return nil, err
		}
	} else if item.Subtitle != nil {
		value := *item.Subtitle
		summary.Subtitle = &value
	}
	return summary, nil
}

// Validate checks the CXF item and Paw metadata.
func (item *Item) Validate() error {
	if item == nil {
		return fmt.Errorf("item is nil")
	}
	if err := item.Item.Validate(); err != nil {
		return fmt.Errorf("invalid CXF item: %w", err)
	}
	if !validItemType(item.Metadata.Type) {
		return fmt.Errorf("invalid Paw item type %d", item.Metadata.Type)
	}
	if _, _, err := findItemExtension(item.Extensions); err != nil {
		return err
	}
	if _, err := item.History(); err != nil {
		return err
	}
	return nil
}

// MarshalJSON encodes CXF fields and Paw metadata in the item extension.
func (item *Item) MarshalJSON() ([]byte, error) {
	if err := item.Validate(); err != nil {
		return nil, err
	}
	extensions := make([]jsontext.Value, 0, len(item.Extensions))
	for _, extension := range item.Extensions {
		var header struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(extension, &header); err != nil {
			return nil, fmt.Errorf("cannot decode item extension name")
		}
		if header.Name != itemHashExtensionName {
			extensions = append(extensions, extension)
		}
	}
	index, raw, err := findItemExtension(extensions)
	if err != nil {
		return nil, err
	}
	encoded, err := encodeItemExtension(raw, item.Metadata)
	if err != nil {
		return nil, err
	}
	if index < 0 {
		extensions = append(extensions, encoded)
	} else {
		extensions[index] = encoded
	}

	document := item.Item
	document.Extensions = extensions
	return json.Marshal(document, json.Deterministic(true))
}

// UnmarshalJSON decodes a CXF item and its Paw metadata atomically.
func (item *Item) UnmarshalJSON(data []byte) error {
	if item == nil {
		return fmt.Errorf("item is nil")
	}
	var document cxf.Item
	if err := json.Unmarshal(data, &document); err != nil {
		return fmt.Errorf("cannot decode CXF item: %w", err)
	}
	metadata, _, err := findItemExtension(document.Extensions)
	if err != nil {
		return err
	}
	if metadata < 0 {
		return fmt.Errorf("missing Paw item metadata")
	}
	decoded, err := decodeItemExtension(document.Extensions[metadata])
	if err != nil {
		return err
	}
	*item = Item{Item: document, Metadata: decoded}
	return nil
}

// findItemExtension returns the Paw metadata extension and its position.
func findItemExtension(extensions []jsontext.Value) (int, jsontext.Value, error) {
	index := -1
	var raw jsontext.Value
	for i, extension := range extensions {
		var header struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(extension, &header); err != nil {
			return -1, nil, fmt.Errorf("cannot decode item extension name")
		}
		if header.Name != itemExtensionName {
			continue
		}
		if index >= 0 {
			return -1, nil, fmt.Errorf("duplicate Paw item metadata")
		}
		index = i
		raw = extension
	}
	return index, raw, nil
}

// decodeItemExtension reads the Paw fields from its extension.
func decodeItemExtension(raw jsontext.Value) (ItemMetadata, error) {
	var extension struct {
		Name       string    `json:"name"`
		Type       *ItemType `json:"type"`
		Favicon    *Favicon  `json:"favicon"`
		AddToAgent bool      `json:"addToAgent"`
	}
	if err := json.Unmarshal(raw, &extension); err != nil {
		return ItemMetadata{}, fmt.Errorf("cannot decode Paw item metadata")
	}
	if extension.Name != itemExtensionName || extension.Type == nil || !validItemType(*extension.Type) {
		return ItemMetadata{}, fmt.Errorf("invalid Paw item metadata")
	}
	return ItemMetadata{Type: *extension.Type, Favicon: extension.Favicon, AddToAgent: extension.AddToAgent}, nil
}

// encodeItemExtension updates known Paw fields and preserves unknown members.
func encodeItemExtension(raw jsontext.Value, metadata ItemMetadata) (jsontext.Value, error) {
	fields := make(map[string]jsontext.Value)
	if len(raw) != 0 {
		if err := json.Unmarshal(raw, &fields); err != nil {
			return nil, fmt.Errorf("cannot decode Paw item metadata")
		}
	}
	name, err := json.Marshal(itemExtensionName, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("cannot encode Paw item metadata")
	}
	typeValue, err := json.Marshal(metadata.Type, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("cannot encode Paw item metadata")
	}
	fields["name"] = name
	fields["type"] = typeValue
	if metadata.AddToAgent {
		fields["addToAgent"], err = json.Marshal(true, json.Deterministic(true))
		if err != nil {
			return nil, fmt.Errorf("cannot encode Paw item metadata")
		}
	} else {
		delete(fields, "addToAgent")
	}
	if metadata.Favicon == nil {
		delete(fields, "favicon")
	} else {
		favicon, err := encodeItemFavicon(fields["favicon"], metadata.Favicon)
		if err != nil {
			return nil, fmt.Errorf("cannot encode Paw item favicon")
		}
		fields["favicon"] = favicon
	}
	encoded, err := json.Marshal(fields, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("cannot encode Paw item metadata")
	}
	return encoded, nil
}

// encodeItemFavicon preserves unknown icon fields while updating Paw's fields.
func encodeItemFavicon(raw jsontext.Value, favicon *Favicon) (jsontext.Value, error) {
	fields := make(map[string]jsontext.Value)
	if len(raw) != 0 {
		if err := json.Unmarshal(raw, &fields); err != nil {
			return nil, err
		}
	}
	if fields == nil {
		fields = make(map[string]jsontext.Value)
	}
	encoded, err := json.Marshal(favicon, json.Deterministic(true))
	if err != nil {
		return nil, err
	}
	var known map[string]jsontext.Value
	if err := json.Unmarshal(encoded, &known); err != nil {
		return nil, err
	}
	// Remove omitted known fields so clearing a field also clears its stored value.
	for _, name := range []string{"host", "data", "format"} {
		delete(fields, name)
	}
	for name, value := range known {
		fields[name] = value
	}
	return json.Marshal(fields, json.Deterministic(true))
}

// validItemType reports whether itemType is a supported Paw item category.
func validItemType(itemType ItemType) bool {
	switch itemType {
	case NoteItemType, PasswordItemType, LoginItemType, SSHKeyItemType, APIKeyItemType, CreditCardItemType, WiFiItemType:
		return true
	default:
		return false
	}
}

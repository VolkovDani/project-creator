// Package connectioncursor encodes the repository's versioned connection cursors.
package connectioncursor

import (
	"encoding/base64"
	"encoding/json"
	"errors"
)

var ErrInvalid = errors.New("invalid pagination cursor")

type Cursor struct {
	Version int    `json:"v"`
	Kind    string `json:"k"`
	Scope   string `json:"s"`
	Key     string `json:"x"`
	ID      string `json:"i"`
}

func Encode(kind, scope, key, id string) string {
	raw, _ := json.Marshal(Cursor{Version: 1, Kind: kind, Scope: scope, Key: key, ID: id})
	return base64.RawURLEncoding.EncodeToString(raw)
}

func Decode(value, kind, scope string) (Cursor, error) {
	var cursor Cursor
	if len(value) == 0 || len(value) > 8192 {
		return Cursor{}, ErrInvalid
	}
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || json.Unmarshal(raw, &cursor) != nil || cursor.Version != 1 || cursor.Kind != kind ||
		cursor.Scope != scope || cursor.Key == "" || cursor.ID == "" {
		return Cursor{}, ErrInvalid
	}
	return cursor, nil
}

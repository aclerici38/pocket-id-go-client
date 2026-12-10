package client

import "encoding/base64"

// ClientID is a raw client ID used as a path parameter, not a JSON field.
type ClientID string

// MarshalText encodes the ID as a single path segment decoded by Pocket ID.
func (id ClientID) MarshalText() ([]byte, error) {
	return []byte("~" + base64.RawURLEncoding.EncodeToString([]byte(id))), nil
}

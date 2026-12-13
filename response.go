package pve

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// RawValue retains an unspecified JSON value without losing integer precision.
type RawValue = jsontext.Value

// Object holds fields with no fixed schema, including new server properties.
type Object map[string]RawValue

// Metadata contains the optional siblings of data in a JSON response.
type Metadata struct {
	Total   *int64   `json:"total"`
	Changes RawValue `json:"changes"`
}

// APIError keeps server diagnostics separate from its log-safe error string.
type APIError struct {
	StatusCode int
	Message    string
	Errors     map[string]string
}

func (e *APIError) Error() string {
	if len(e.Errors) != 0 {
		return fmt.Sprintf("pve: HTTP %d (%d parameter errors)", e.StatusCode, len(e.Errors))
	}
	return fmt.Sprintf("pve: HTTP %d", e.StatusCode)
}

type envelope struct {
	Metadata
	Data    payload           `json:"data"`
	Message string            `json:"message"`
	Errors  map[string]string `json:"errors"`
}

type payload struct {
	dst  any
	seen bool
}

func (p *payload) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	p.seen = true
	if p.dst == nil {
		return d.SkipValue()
	}
	return json.UnmarshalDecode(d, p.dst, wireOptions)
}

func responseError(resp *http.Response) *APIError {
	const maxErrorSize = 64 << 10
	err := &APIError{StatusCode: resp.StatusCode}
	var body envelope
	if json.UnmarshalRead(io.LimitReader(resp.Body, maxErrorSize), &body) == nil {
		err.Message = body.Message
		err.Errors = body.Errors
	}
	if err.Message == "" {
		// Authentication errors can have only an HTTP reason phrase.
		_, err.Message, _ = strings.Cut(resp.Status, " ")
	}
	return err
}

func (r route) sendJSON(req *http.Request, dst any) (Metadata, error) {
	resp, err := r.send(req)
	if err != nil {
		return Metadata{}, err
	}
	defer resp.Body.Close()
	var body envelope
	body.Data.dst = dst
	if err := json.UnmarshalRead(resp.Body, &body, wireOptions); err != nil {
		return Metadata{}, fmt.Errorf("pve: decode %s response: %w", req.Method, err)
	}
	if len(body.Errors) != 0 {
		return Metadata{}, &APIError{StatusCode: resp.StatusCode, Message: body.Message, Errors: body.Errors}
	}
	if !body.Data.seen {
		return Metadata{}, errors.New("pve: response has no data field")
	}
	if indexed, ok := dst.(interface{ unpack() error }); ok {
		if err := indexed.unpack(); err != nil {
			return Metadata{}, err
		}
	}
	return body.Metadata, nil
}

// Perl scalars can arrive quoted or numeric depending on their last use.
var wireOptions = json.WithUnmarshalers(json.JoinUnmarshalers(
	json.UnmarshalFromFunc(readBackupDefaults),
	json.UnmarshalFromFunc(readBool),
	json.UnmarshalFromFunc(readString),
	json.UnmarshalFromFunc(readNumber[int]),
	json.UnmarshalFromFunc(readNumber[int64]),
	json.UnmarshalFromFunc(readNumber[float64]),
))

func readNumber[T int | int64 | float64](d *jsontext.Decoder, dst *T) error {
	if d.PeekKind() != '"' {
		return errors.ErrUnsupported
	}
	token, err := d.ReadToken()
	if err != nil {
		return err
	}
	text := token.String()
	if text == "" || strings.TrimSpace(text) == "null" {
		return errors.New("invalid quoted number")
	}
	return json.Unmarshal([]byte(text), dst)
}

func readString(d *jsontext.Decoder, dst *string) error {
	switch d.PeekKind() {
	case '0', 't', 'f':
		token, err := d.ReadToken()
		if err != nil {
			return err
		}
		*dst = token.String()
		return nil
	default:
		return errors.ErrUnsupported
	}
}

func readBool(d *jsontext.Decoder, dst *bool) error {
	if kind := d.PeekKind(); kind != '"' && kind != '0' {
		return errors.ErrUnsupported
	}
	token, err := d.ReadToken()
	if err != nil {
		return err
	}
	switch strings.ToLower(token.String()) {
	case "1", "true", "yes", "on":
		*dst = true
	case "0", "false", "no", "off":
		*dst = false
	default:
		return errors.New("invalid PVE boolean")
	}
	return nil
}

func unescape(value *string) error {
	if value == nil {
		return nil
	}
	text, err := url.PathUnescape(*value)
	if err != nil {
		return fmt.Errorf("pve: decode URL-encoded property: %w", err)
	}
	*value = text
	return nil
}

func unpack(extra Object, targets map[string]*map[int]string) error {
	for name, raw := range extra {
		prefix := strings.TrimRight(name, "0123456789")
		dst := targets[prefix]
		if dst == nil || prefix == name {
			continue
		}
		index, err := strconv.Atoi(name[len(prefix):])
		if err != nil {
			return fmt.Errorf("pve: decode index for %q: %w", name, err)
		}
		var value string
		if err := json.Unmarshal(raw, &value, wireOptions); err != nil {
			return fmt.Errorf("pve: decode %q: %w", name, err)
		}
		if *dst == nil {
			*dst = make(map[int]string)
		}
		(*dst)[index] = value
	}
	return nil
}

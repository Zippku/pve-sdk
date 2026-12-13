package pve

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"maps"
	"slices"
	"strings"
)

// PVE expands two property strings and joins exclude-path in the defaults API.
func readBackupDefaults(d *jsontext.Decoder, dst *NodeVZDumpDefaultsResult) error {
	type defaults NodeVZDumpDefaultsResult
	var wire struct {
		*defaults
		Fleecing    RawValue `json:"fleecing"`
		Performance RawValue `json:"performance"`
		ExcludePath RawValue `json:"exclude-path"`
	}
	wire.defaults = (*defaults)(dst)
	if err := json.UnmarshalDecode(d, &wire); err != nil {
		return err
	}
	if err := backupProperty(wire.Fleecing, &dst.Fleecing); err != nil {
		return err
	}
	if err := backupProperty(wire.Performance, &dst.Performance); err != nil {
		return err
	}
	switch wire.ExcludePath.Kind() {
	case jsontext.KindInvalid, 'n':
		dst.ExcludePath = nil
	case '"':
		var paths string
		if err := json.Unmarshal(wire.ExcludePath, &paths); err != nil {
			return err
		}
		dst.ExcludePath = strings.Split(paths, ",")
	default:
		return json.Unmarshal(wire.ExcludePath, &dst.ExcludePath)
	}
	return nil
}

func backupProperty(raw RawValue, dst **string) error {
	if len(raw) == 0 || raw.Kind() == 'n' {
		*dst = nil
		return nil
	}
	if raw.Kind() == '"' {
		return json.Unmarshal(raw, dst)
	}
	var fields Object
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	var b strings.Builder
	for _, key := range slices.Sorted(maps.Keys(fields)) {
		v := fields[key]
		var value string
		switch v.Kind() {
		case 'n':
			continue
		case 't':
			value = "1"
		case 'f':
			value = "0"
		case '0':
			value = string(v)
		case '"':
			if err := json.Unmarshal(v, &value); err != nil {
				return err
			}
		default:
			return errors.New("pve: invalid backup property value")
		}
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(key)
		b.WriteByte('=')
		b.WriteString(value)
	}
	*dst = new(b.String())
	return nil
}

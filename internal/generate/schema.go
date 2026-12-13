package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"time"
)

const (
	docs     = "https://pve.proxmox.com/pve-docs/"
	viewer   = docs + "api-viewer/"
	snapshot = "internal/generate/schema.json"
)

var validRoute = regexp.MustCompile(`^(/[a-zA-Z0-9_-]+|/\{[a-zA-Z0-9_-]+\})+$`)

type document struct {
	Version    string      `json:"version"`
	SHA256     string      `json:"sha256"`
	Operations []operation `json:"operations"`
}

type operation struct {
	Method     string           `json:"method"`
	Path       string           `json:"path"`
	TicketOnly bool             `json:"ticketOnly,omitempty"`
	Params     map[string]field `json:"params,omitempty"`
	Returns    field            `json:"returns"`
}

type bit int

func (b *bit) UnmarshalJSON(data []byte) error {
	switch string(data) {
	case "0", `"0"`:
		*b = 0
	case "1", `"1"`:
		*b = 1
	default:
		return fmt.Errorf("invalid schema flag %s", data)
	}
	return nil
}

type wireFormat string

func (f *wireFormat) UnmarshalJSON(data []byte) error {
	// Other formats constrain validation but do not change the wire encoding.
	if string(data) == `"urlencoded"` {
		*f = "urlencoded"
	}
	return nil
}

type additionalProperties struct{ *field }

func (a *additionalProperties) UnmarshalJSON(data []byte) error {
	// PVE uses both open-object flags and schemas for keyed objects.
	switch string(data) {
	case "0", "1", "false", "true":
		return nil
	}
	return json.Unmarshal(data, &a.field)
}

type field struct {
	Type       string               `json:"type,omitempty"`
	Format     wireFormat           `json:"format,omitempty"`
	Enum       []string             `json:"enum,omitempty"`
	Additional additionalProperties `json:"additionalProperties,omitzero"`
	Optional   bit                  `json:"optional,omitempty"`
	Properties map[string]field     `json:"properties,omitempty"`
	Items      *field               `json:"items,omitempty"`
	OneOf      []field              `json:"oneOf,omitempty"`
	AllOf      []field              `json:"allOf,omitempty"`
	Selector   string               `json:"type-property,omitempty"`
}

type endpoint struct {
	Path     string     `json:"path"`
	Children []endpoint `json:"children"`
	Info     map[string]struct {
		Method     string `json:"method"`
		AllowToken *bit   `json:"allowtoken"`
		Parameters field  `json:"parameters"`
		Returns    field  `json:"returns"`
	} `json:"info"`
}

func download(version string) (document, error) {
	client := http.Client{Timeout: 45 * time.Second}
	index, err := fetch(&client, docs+"index.html")
	if err != nil {
		return document{}, err
	}
	if !bytes.Contains(index, []byte(`<span id="revnumber">version `+version+`,`)) {
		return document{}, fmt.Errorf("check documentation version %s against %s", version, docs)
	}
	data, err := fetch(&client, viewer+"apidoc.js")
	if err != nil {
		return document{}, err
	}
	return parseSchema(data, version)
}

func fetch(client *http.Client, url string) ([]byte, error) {
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: %s", url, resp.Status)
	}
	return io.ReadAll(resp.Body)
}

func parseSchema(data []byte, version string) (document, error) {
	data, ok := bytes.CutPrefix(bytes.TrimSpace(data), []byte("const apiSchema ="))
	if !ok {
		return document{}, errors.New("missing API viewer schema declaration")
	}
	data = bytes.TrimSpace(data)
	dec := json.NewDecoder(bytes.NewReader(data))
	var roots []endpoint
	if err := dec.Decode(&roots); err != nil {
		return document{}, fmt.Errorf("parse API viewer: %w", err)
	}
	if len(roots) == 0 || !bytes.HasPrefix(bytes.TrimSpace(data[dec.InputOffset():]), []byte(";")) {
		return document{}, errors.New("incomplete API viewer schema")
	}
	doc := document{Version: version, SHA256: fmt.Sprintf("%x", sha256.Sum256(data[:dec.InputOffset()]))}
	if err := doc.walk(roots); err != nil {
		return document{}, err
	}
	if len(doc.Operations) == 0 {
		return document{}, errors.New("empty API viewer schema")
	}
	return doc, nil
}

func (d *document) walk(nodes []endpoint) error {
	for _, node := range nodes {
		for _, method := range slices.Sorted(maps.Keys(node.Info)) {
			info := node.Info[method]
			if method != info.Method || !validRoute.MatchString(node.Path) || info.AllowToken == nil {
				return fmt.Errorf("invalid endpoint %s %q", method, node.Path)
			}
			params := make(map[string]field)
			if err := collect(params, info.Parameters, method); err != nil {
				return fmt.Errorf("%s %s: %w", method, node.Path, err)
			}
			if err := normalize(&info.Returns); err != nil {
				return fmt.Errorf("%s %s result: %w", method, node.Path, err)
			}
			d.Operations = append(d.Operations, operation{
				Method: method, Path: node.Path, TicketOnly: *info.AllowToken == 0,
				Params: params, Returns: info.Returns,
			})
		}
		if err := d.walk(node.Children); err != nil {
			return err
		}
	}
	return nil
}

func normalize(f *field) error {
	if f.Type == "" && len(f.Enum) > 0 {
		f.Type = "string"
	}
	f.Enum = nil
	if f.Additional.field != nil {
		if err := normalize(f.Additional.field); err != nil {
			return fmt.Errorf("additional properties: %w", err)
		}
	}
	// SDN protocol variants share an array type, not a property schema.
	for _, variant := range f.OneOf {
		if variant.Items == nil || variant.Items.Type != "string" || f.Type != "array" {
			return fmt.Errorf("unsupported %q variants", f.Type)
		}
		f.Optional = max(f.Optional, variant.Optional)
		f.Items = variant.Items
	}
	f.OneOf = nil
	f.Selector = ""
	for name, child := range f.Properties {
		if err := normalize(&child); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		f.Properties[name] = child
	}
	if f.Items != nil {
		return normalize(f.Items)
	}
	return nil
}

func collect(params map[string]field, schema field, method string) error {
	for name, f := range schema.Properties {
		if err := normalize(&f); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		params[name] = f
	}
	for _, part := range schema.AllOf {
		if err := collect(params, part, method); err != nil {
			return err
		}
	}
	if len(schema.OneOf) == 0 {
		return nil
	}
	// The server selects the variant on updates and HA migrations.
	if schema.Selector != "" {
		selector := field{Type: "string"}
		if method != "POST" || schema.Selector == "resource-type" {
			selector.Optional = 1
		}
		params[schema.Selector] = selector
	}
	counts := make(map[string]int)
	for _, variant := range schema.OneOf {
		for k, v := range variant.Properties {
			if err := normalize(&v); err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
			if prev, ok := params[k]; ok {
				if prev.Type != v.Type {
					return fmt.Errorf("conflicting types for %q", k)
				}
				v.Optional = max(prev.Optional, v.Optional)
			}
			params[k] = v
			counts[k]++
		}
	}
	for k, count := range counts {
		if count < len(schema.OneOf) {
			v := params[k]
			v.Optional = 1
			params[k] = v
		}
	}
	return nil
}

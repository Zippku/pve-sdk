package pve

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

type parameters struct {
	url.Values
	lists   []string
	useJSON bool
}

func (p parameters) body() (io.Reader, string, error) {
	if !p.useJSON {
		return strings.NewReader(p.Encode()), "application/x-www-form-urlencoded", nil
	}
	// pveproxy's form parser drops empty values and cannot represent empty lists.
	fields := make(map[string]any, len(p.Values))
	for k, values := range p.Values {
		if slices.Contains(p.lists, k) {
			fields[k] = values
		} else {
			fields[k] = values[0]
		}
	}
	data, err := json.Marshal(fields)
	if err != nil {
		return nil, "", fmt.Errorf("pve: encode body: %w", err)
	}
	return bytes.NewReader(data), "application/json", nil
}

func encode(params any) (parameters, error) {
	if params == nil {
		return parameters{}, nil
	}
	if values, ok := params.(url.Values); ok {
		return parameters{Values: values}, nil
	}
	v := reflect.ValueOf(params).Elem()
	if !v.IsValid() {
		return parameters{}, nil
	}
	p := parameters{Values: make(url.Values)}
	t := v.Type()
	for i := range v.NumField() {
		f := v.Field(i)
		if f.Kind() == reflect.Pointer {
			if f.IsNil() {
				continue
			}
			f = f.Elem()
		}
		key, option, _ := strings.Cut(t.Field(i).Tag.Get("pve"), ",")
		switch f.Kind() {
		case reflect.Slice:
			if option == "required" && f.Len() == 0 {
				return parameters{}, fmt.Errorf("pve: %s requires at least one value", key)
			}
			if f.IsNil() {
				continue
			}
			list := make([]string, f.Len())
			for j := range list {
				list[j] = scalar(f.Index(j))
			}
			p.lists = append(p.lists, key)
			p.Values[key] = list
			p.useJSON = p.useJSON || len(list) == 0 || slices.Contains(list, "") || len(list) == 1 && list[0] == "0"
		case reflect.Map:
			prefix := strings.TrimSuffix(key, "[n]")
			for it := f.MapRange(); it.Next(); {
				index := it.Key().Int()
				if index < 0 {
					return parameters{}, fmt.Errorf("pve: negative index for %s", key)
				}
				value := scalar(it.Value())
				p.useJSON = p.useJSON || value == ""
				p.Set(prefix+strconv.FormatInt(index, 10), value)
			}
		default:
			value := scalar(f)
			if option == "urlencoded" {
				value = strings.ReplaceAll(url.QueryEscape(value), "+", "%20")
			}
			p.useJSON = p.useJSON || value == ""
			p.Set(key, value)
		}
	}
	return p, nil
}

func scalar(v reflect.Value) string {
	switch v.Kind() {
	case reflect.Bool:
		if v.Bool() {
			return "1"
		}
		return "0"
	case reflect.Int, reflect.Int64:
		return strconv.FormatInt(v.Int(), 10)
	case reflect.Float64:
		return strconv.FormatFloat(v.Float(), 'f', -1, 64)
	default:
		return v.String()
	}
}

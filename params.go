package pve

import (
	"fmt"
	"net/url"
	"reflect"
	"strconv"
	"strings"
)

func encode(params any) (url.Values, error) {
	if params == nil {
		return nil, nil
	}
	if values, ok := params.(url.Values); ok {
		return values, nil
	}
	v := reflect.ValueOf(params).Elem()
	if !v.IsValid() {
		return nil, nil
	}
	values := make(url.Values)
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
				return nil, fmt.Errorf("pve: %s requires at least one value", key)
			}
			for j := range f.Len() {
				values.Add(key, scalar(f.Index(j)))
			}
		case reflect.Map:
			prefix := strings.TrimSuffix(key, "[n]")
			for it := f.MapRange(); it.Next(); {
				index := it.Key().Int()
				if index < 0 {
					return nil, fmt.Errorf("pve: negative index for %s", key)
				}
				values.Set(prefix+strconv.FormatInt(index, 10), scalar(it.Value()))
			}
		default:
			values.Set(key, scalar(f))
		}
	}
	return values, nil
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

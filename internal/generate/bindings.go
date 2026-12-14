package main

import (
	"bytes"
	"fmt"
	"maps"
	"slices"
	"strings"
)

func receiver(r resource) (string, string) {
	if r.Name == "Client" {
		return "c *Client", "c.root()"
	}
	return "r " + r.Name, "r.route"
}

func routeExpr(base, path string) (string, string) {
	if path == "" {
		return "", base
	}
	var signature, args string
	for _, k := range variables(path) {
		arg := strings.NewReplacer("-", "", "_", "").Replace(k)
		switch k {
		case "vmid", "order", "pos", "osdid", "url_seq":
			signature += ", " + arg + " int"
			args += ", strconv.Itoa(" + arg + ")"
		default:
			if arg == "type" {
				arg = "kind"
			}
			signature += ", " + arg + " string"
			args += ", " + arg
		}
	}
	return signature, fmt.Sprintf("%s.child(%q%s)", base, path, args)
}

func writeResource(b *bytes.Buffer, r resource) {
	parent := resources[slices.IndexFunc(resources, func(p resource) bool { return p.Name == r.Parent })]
	recv, base := receiver(parent)
	sig, expr := routeExpr(base, strings.TrimPrefix(r.Path, parent.Path))
	fmt.Fprintf(b, "// %s scopes requests to %s.\ntype %s struct { route }\n\n", r.Name, r.Path, r.Name)
	fmt.Fprintf(b, "func (%s) %s(%s) %s { return %s{%s} }\n\n", recv, r.Accessor, strings.TrimPrefix(sig, ", "), r.Name, r.Name, expr)
}

func writeMethod(b *bytes.Buffer, r resource, op operation, name, path string) error {
	recv, base := receiver(r)
	sig, expr := routeExpr(base, path)
	if op.TicketOnly {
		expr += ".ticketOnly()"
	}
	prefix := strings.TrimPrefix(r.Name, "Client") + name
	if prefix == "NodeStorageUpload" {
		// The public HTTP endpoint consumes multipart, not the proxy's tmpfilename.
		return nil
	}
	params := maps.Clone(op.Params)
	for _, k := range variables(op.Path) {
		delete(params, k)
	}
	if prefix == "TaskLog" {
		delete(params, "download")
	}
	arg := "nil"
	if len(params) > 0 {
		paramType, err := writeParams(b, prefix+"Params", params)
		if err != nil {
			return err
		}
		sig += ", params " + paramType
		arg = "params"
		if !strings.HasPrefix(paramType, "*") {
			arg = "&params"
		}
	}
	var result, call string
	switch {
	case strings.HasSuffix(path, "websocket"):
		result = "*websocket.Conn"
		call = fmt.Sprintf("%s.dial(ctx, %s)", expr, arg)
	case prefix == "NodeStorageFileRestoreDownload" || prefix == "NodeJournal":
		result = "io.ReadCloser"
		call = fmt.Sprintf("%s.stream(ctx, %s)", expr, arg)
	case r.Name == "GuestAgent" && op.Returns.Type == "object" && len(op.Returns.Properties) == 0:
		result = "Object"
		call = fmt.Sprintf("guestRequest(ctx, %s, %q, %s)", expr, op.Method, arg)
	case op.Returns.Type == "null":
		call = fmt.Sprintf("%s.execute(ctx, %q, %s)", expr, op.Method, arg)
	default:
		var err error
		result, err = resultType(b, prefix+"Result", "", op.Returns)
		if err != nil {
			return err
		}
		call = fmt.Sprintf("request[%s](ctx, %s, %q, %s)", result, expr, op.Method, arg)
	}
	ret := "error"
	if result != "" {
		ret = "(" + result + ", error)"
	}
	fmt.Fprintf(b, "// %s calls %s %s.\n", name, op.Method, op.Path)
	if result == "io.ReadCloser" || result == "*websocket.Conn" {
		fmt.Fprintln(b, "// The caller must close the returned stream.")
	}
	fmt.Fprintf(b, "func (%s) %s(ctx context.Context%s) %s { return %s }\n\n", recv, name, sig, ret, call)
	return nil
}

func scalar(key string, f field) (string, error) {
	switch f.Type {
	case "string":
		return "string", nil
	case "number":
		return "float64", nil
	case "integer":
		switch key {
		case "vmid", "newid", "port", "cores", "sockets", "limit", "start", "timeout", "pos", "pid", "n":
			return "int", nil
		}
		return "int64", nil
	case "boolean":
		return "bool", nil
	default:
		return "", fmt.Errorf("unsupported type %q for %q", f.Type, key)
	}
}

func writeParams(b *bytes.Buffer, name string, params map[string]field) (string, error) {
	fmt.Fprintf(b, "type %s struct {\n", name)
	required := false
	for _, k := range slices.Sorted(maps.Keys(params)) {
		f := params[k]
		item := f
		if f.Type == "array" {
			if f.Items == nil {
				return "", fmt.Errorf("missing item type for %q", k)
			}
			item = *f.Items
		}
		typ, err := scalar(k, item)
		if err != nil {
			return "", err
		}
		tag := k
		if f.Format == "urlencoded" {
			tag += ",urlencoded"
		}
		switch {
		case strings.HasSuffix(k, "[n]"):
			typ = "map[int]" + typ
		case f.Type == "array":
			typ = "[]" + typ
			if f.Optional == 0 {
				tag += ",required"
			}
		case f.Optional != 0:
			typ = "*" + typ
		}
		required = required || f.Optional == 0
		fmt.Fprintf(b, "%s %s `pve:%q`\n", identifier(k), typ, tag)
	}
	fmt.Fprint(b, "}\n\n")
	if !required {
		return "*" + name, nil
	}
	return name, nil
}

func resultType(b *bytes.Buffer, name, key string, f field) (string, error) {
	switch {
	case name == "ClusterNextIDResult":
		return "int", nil
	case f.Additional.field != nil:
		if len(f.Properties) > 0 {
			return "", fmt.Errorf("mixed fixed and dynamic properties in %s", name)
		}
		typ, err := resultType(b, name+"Value", key, *f.Additional.field)
		return "map[string]" + typ, err
	case f.Type == "array" || f.Items != nil:
		if f.Items == nil {
			return "[]RawValue", nil
		}
		typ, err := resultType(b, strings.TrimSuffix(name, "Result")+"Item", key, *f.Items)
		return "[]" + typ, err
	case len(f.Properties) != 0:
		var fields, indexed, decode bytes.Buffer
		for _, k := range slices.Sorted(maps.Keys(f.Properties)) {
			v := f.Properties[k]
			id := identifier(k)
			typ, err := resultType(b, name+id, k, v)
			if err != nil {
				return "", err
			}
			if prefix, ok := strings.CutSuffix(k, "[n]"); ok {
				fmt.Fprintf(&fields, "%s map[int]%s `json:\"-\"`\n", id, typ)
				fmt.Fprintf(&indexed, "%q: &v.%s,\n", prefix, id)
				continue
			}
			if v.Optional != 0 && !strings.HasPrefix(typ, "[]") && !strings.HasPrefix(typ, "map[") && typ != "Object" && typ != "RawValue" {
				typ = "*" + typ
			}
			if v.Format == "urlencoded" {
				if typ != "*string" {
					return "", fmt.Errorf("unexpected URL-encoded field %s.%s", name, id)
				}
				fmt.Fprintf(&decode, "if err := unescape(v.%s); err != nil { return err }\n", id)
			}
			fmt.Fprintf(&fields, "%s %s `json:%q`\n", id, typ, k)
		}
		fmt.Fprintf(b, "type %s struct {\n%sExtra Object `json:\",embed\"`\n}\n\n", name, fields.String())
		if indexed.Len() > 0 || decode.Len() > 0 {
			fmt.Fprintf(b, "func (v *%s) unpack() error {\n%s", name, decode.String())
			if indexed.Len() != 0 {
				fmt.Fprintf(b, "return unpack(v.Extra, map[string]*map[int]string{\n%s})\n", indexed.String())
			} else {
				fmt.Fprintln(b, "return nil")
			}
			fmt.Fprint(b, "}\n\n")
		}
		return name, nil
	case f.Type == "object" || (f.Type == "" && key == ""):
		return "Object", nil
	case f.Type == "" || f.Type == "any":
		return "RawValue", nil
	default:
		return scalar(key, f)
	}
}

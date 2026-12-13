package main

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/coder/websocket"

	pve "github.com/Zippku/pve-sdk"
)

func TestViewerContract(t *testing.T) {
	data, err := os.ReadFile("schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc document
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	get := make(map[string]bool)
	var mu sync.Mutex
	pending := make(map[string]operation)
	for _, op := range doc.Operations {
		if op.Method == "GET" {
			get[op.Path] = true
		}
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Method + " " + r.URL.Path
		mu.Lock()
		op, ok := pending[key]
		delete(pending, key)
		mu.Unlock()
		if !ok {
			t.Errorf("unexpected or repeated call: %s", key)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if strings.HasSuffix(op.Path, "/upload") {
			if err := r.ParseMultipartForm(1024); err != nil || r.FormValue("content") != "iso" || len(r.MultipartForm.File["filename"]) != 1 {
				t.Errorf("%s: invalid multipart request: %v", key, err)
			}
		} else {
			checkForm(t, r, op)
		}
		if strings.HasSuffix(op.Path, "websocket") {
			conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"binary"}})
			if err != nil {
				t.Errorf("%s: upgrade: %v", key, err)
				return
			}
			conn.CloseNow()
			return
		}
		if err := json.MarshalWrite(w, map[string]any{"data": example(op.Returns)}); err != nil {
			t.Errorf("%s: send response: %v", key, err)
		}
	}))
	defer server.Close()
	c, err := pve.New(server.URL, pve.Config{HTTPClient: server.Client(), Ticket: "ticket", CSRFPreventionToken: "csrf"})
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range doc.Operations {
		r := owner(op.Path)
		name := methodName(r, op.Method, strings.TrimPrefix(op.Path, r.Path), get[op.Path])
		t.Run(r.Name+"_"+name, func(t *testing.T) {
			path := op.Path
			for _, key := range variables(path) {
				path = strings.Replace(path, "{"+key+"}", fmt.Sprint(pathValue(key)), 1)
			}
			mu.Lock()
			pending[op.Method+" /api2/json"+path] = op
			mu.Unlock()
			handle := scope(c, r)
			fn := handle.MethodByName(name)
			if !fn.IsValid() {
				t.Fatalf("missing public method for %s %s", op.Method, op.Path)
			}
			results := fn.Call(arguments(t.Context(), fn.Type(), op, r))
			if err := results[len(results)-1].Interface(); err != nil {
				t.Fatalf("%s %s: %v", op.Method, op.Path, err)
			}
			switch stream := results[0].Interface().(type) {
			case io.ReadCloser:
				stream.Close()
			case *websocket.Conn:
				stream.CloseNow()
			default:
				want := canonical(t, example(op.Returns))
				got := canonical(t, stream)
				if !bytes.Equal(got, want) {
					t.Errorf("%s %s returned %s; want %s", op.Method, op.Path, got, want)
				}
			}
		})
	}
	mu.Lock()
	defer mu.Unlock()
	for key := range pending {
		t.Errorf("missing request: %s", key)
	}
}

func canonical(t *testing.T, v any) jsontext.Value {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	value := jsontext.Value(data)
	if err := value.Canonicalize(); err != nil {
		t.Fatal(err)
	}
	return value
}

func pathValue(key string) any {
	switch key {
	case "vmid", "osdid", "pos", "order", "url_seq":
		return 101
	default:
		return "test-" + key
	}
}

func scope(c *pve.Client, r resource) reflect.Value {
	if r.Name == "Client" {
		return reflect.ValueOf(c)
	}
	parent := resources[slices.IndexFunc(resources, func(p resource) bool { return p.Name == r.Parent })]
	var args []reflect.Value
	for _, key := range variables(strings.TrimPrefix(r.Path, parent.Path)) {
		args = append(args, reflect.ValueOf(pathValue(key)))
	}
	return scope(c, parent).MethodByName(r.Accessor).Call(args)[0]
}

func arguments(ctx context.Context, fn reflect.Type, op operation, r resource) []reflect.Value {
	args := []reflect.Value{reflect.ValueOf(ctx)}
	for _, k := range variables(strings.TrimPrefix(op.Path, r.Path)) {
		args = append(args, reflect.ValueOf(pathValue(k)))
	}
	if strings.HasSuffix(op.Path, "/upload") {
		p := pve.UploadParams{Content: "iso", Filename: "boot.iso", Size: 3}
		return append(args, reflect.ValueOf(p), reflect.ValueOf(strings.NewReader("iso")))
	}
	if fn.NumIn() == len(args) {
		return args
	}
	typ := fn.In(len(args))
	p := reflect.New(typ).Elem()
	fields := p
	if typ.Kind() == reflect.Pointer {
		p.Set(reflect.New(typ.Elem()))
		fields = p.Elem()
	}
	for i := range fields.NumField() {
		setValue(fields.Field(i))
	}
	return append(args, p)
}

func setValue(v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		setValue(v.Elem())
	case reflect.Map:
		v.Set(reflect.ValueOf(map[int]string{3: "test +&="}))
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 2, 2))
		setValue(v.Index(0))
		setValue(v.Index(1))
	case reflect.String:
		v.SetString("test +&=")
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Float64:
		v.SetFloat(1.5)
	case reflect.Int, reflect.Int64:
		v.SetInt(101)
	}
}

func checkForm(t *testing.T, r *http.Request, op operation) {
	t.Helper()
	if err := r.ParseForm(); err != nil {
		t.Errorf("%s %s: parse form: %v", op.Method, op.Path, err)
		return
	}
	want := make(url.Values)
	for key, f := range op.Params {
		if strings.Contains(op.Path, "{"+key+"}") || key == "download" && strings.HasSuffix(op.Path, "/log") {
			continue
		}
		key = strings.Replace(key, "[n]", "3", 1)
		n := 1
		if f.Type == "array" {
			n = 2
			f = *f.Items
		}
		for range n {
			value := map[string]string{"boolean": "1", "integer": "101", "number": "1.5", "string": "test +&="}[f.Type]
			if f.Format == "urlencoded" {
				value = "test%20%2B%26%3D"
			}
			want.Add(key, value)
		}
	}
	got := r.URL.Query()
	if op.Method == "POST" || op.Method == "PUT" {
		if r.URL.RawQuery != "" {
			t.Errorf("%s %s: unexpected query %s", op.Method, op.Path, r.URL.RawQuery)
		}
		got = r.PostForm
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s %s: got %v, want %v", op.Method, op.Path, got, want)
	}
}

func example(f field) any {
	switch f.Type {
	case "integer":
		return 123
	case "number":
		return 0.25
	case "boolean":
		return true
	case "string":
		return "sample"
	case "null":
		return nil
	}
	if f.Items != nil {
		return []any{example(*f.Items)}
	}
	if f.Type == "array" {
		return []any{"any"}
	}
	if f.Additional.field != nil {
		return map[string]any{"node-01": example(*f.Additional.field)}
	}
	obj := make(map[string]any)
	for k, v := range f.Properties {
		obj[strings.Replace(k, "[n]", "3", 1)] = example(v)
	}
	return obj
}

func TestSchemaVariants(t *testing.T) {
	data := []byte(`const apiSchema = [{"path":"/storage","info":{"POST":{
		"method":"POST","allowtoken":1,"parameters":{"allOf":[
		{"properties":{"storage":{"type":"string"}}},
		{"type-property":"type","oneOf":[
		{"properties":{"path":{"type":"string"},"enabled":{"type":"boolean","optional":"1"}}},
		{"properties":{"enabled":{"type":"boolean"}}}]}
		]},"returns":{"type":"null"}}}}];`)
	doc, err := parseSchema(data, "9.3.1")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]field{
		"type": {Type: "string"}, "storage": {Type: "string"},
		"path": {Type: "string", Optional: 1}, "enabled": {Type: "boolean", Optional: 1},
	}
	if got := doc.Operations[0].Params; !reflect.DeepEqual(got, want) {
		t.Errorf("storage parameters = %v, want %v", got, want)
	}
}

func TestRejectIncompleteViewer(t *testing.T) {
	for _, input := range []string{
		`<html>error</html>`,
		`const apiSchema = [];`,
		`const apiSchema = [{"path":"/nodes"}]`,
		`const apiSchema = [{"path":"/nodes"}];`,
		`const apiSchema = [{"path":"/nodes/{node","info":{"GET":{"method":"GET","allowtoken":1}}}];`,
		`const apiSchema = [{"path":"/nodes","info":{"GET":{"method":"GET"}}}];`,
	} {
		if _, err := parseSchema([]byte(input), "9.3.1"); err == nil {
			t.Errorf("parseSchema(%q) accepted incomplete input", input)
		}
	}
}

func TestRejectIncompleteSnapshot(t *testing.T) {
	for _, doc := range []document{
		{Version: "9.3.1", SHA256: strings.Repeat("a", 64)},
		{Operations: []operation{{Method: "GET", Path: "/version"}}},
		{Version: "9.3.1", SHA256: strings.Repeat("a", 64), Operations: []operation{{Method: "GET", Path: "/nodes/{node"}}},
	} {
		if _, _, err := generate(doc); err == nil {
			t.Errorf("generate accepted invalid snapshot %+v", doc)
		}
	}
}

func TestKeyedResults(t *testing.T) {
	data := []byte(`const apiSchema = [{"path":"/cluster/status","info":{"GET":{
		"method":"GET","allowtoken":1,"returns":{"type":"object","properties":{
			"nodes":{"type":"object","additionalProperties":{"type":"object","properties":{
				"state":{"enum":["online","offline"]},"tags":{"type":"array","items":{"type":"string"}}
			}}},"extra":{"type":"object","additionalProperties":1}
		}}
	}}}];`)
	doc, err := parseSchema(data, "9.3.1")
	if err != nil {
		t.Fatal(err)
	}
	props := doc.Operations[0].Returns.Properties
	nodes := props["nodes"].Additional.field
	if nodes == nil || nodes.Properties["state"].Type != "string" || nodes.Properties["tags"].Items.Type != "string" {
		t.Fatalf("lost keyed result fields: %+v", nodes)
	}
	if props["extra"].Additional.field != nil {
		t.Error("open object treated as a typed map")
	}
}

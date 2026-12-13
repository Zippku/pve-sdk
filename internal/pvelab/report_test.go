//go:build linux && amd64

package main

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	pve "github.com/Zippku/pve-sdk"
)

func inventoryReport(t *testing.T) *report {
	t.Helper()
	r, err := newReport("../generate/schema.json", "single")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestEvidenceIsRedacted(t *testing.T) {
	r := inventoryReport(t)
	const canary = "private-canary"
	r.begin("install")
	r.observe("GET", "/api2/json/nodes/"+canary+"/storage/local/content/a%2Fb", readPassed)
	r.observe("GET", "/api2/json/nodes/"+canary+"/storage/local/content/a%2Fb", passed)
	r.observe("GET", "/api2/json/cluster/options", readPassed)
	r.observe("DELETE", "/api2/json/access/users/"+canary, attempted)
	r.finish(true)
	r.begin("access")
	r.observe("POST", "/api2/json/pools", passed)
	r.finish(false)
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte(canary)) || bytes.Contains(data, []byte("a%2Fb")) {
		t.Fatal("concrete identifiers leaked")
	}
	count, complete, err := validate(inventoryReport(t), data)
	if err != nil || complete || count != 2 {
		t.Fatalf("verification = %d, %t, %v", count, complete, err)
	}
	states := make(map[string]string)
	for _, op := range r.Operations {
		states[op.Method+" "+op.Path] = op.State
	}
	if states["GET /nodes/{node}/storage/{storage}/content/{volume}"] != passed || states["GET /cluster/options"] != readPassed || states["DELETE /access/users/{userid}"] != attempted || states["POST /pools"] != attempted || states["GET /version"] != unexercised {
		t.Error("misclassified successful, rejected or unexercised requests")
	}
	for _, bad := range [][]byte{
		bytes.Replace(data, []byte(`"version":`), []byte(`"raw":"private-canary","version":`), 1),
		bytes.Replace(data, []byte("{node}"), []byte(canary), 1),
		bytes.Replace(data, []byte(passed), []byte(canary), 1),
		bytes.Replace(data, []byte("install"), []byte(canary), 1),
	} {
		if _, _, err := validate(inventoryReport(t), bad); err == nil {
			t.Error("untrusted report accepted")
		}
	}
}

func TestErrorRedaction(t *testing.T) {
	for _, err := range []error{
		&url.Error{URL: "https://example.invalid/?ticket=private-canary", Err: errors.New("private-canary")},
		&pve.TaskError{ExitStatus: "private-canary"},
		&pve.APIError{StatusCode: 400, Message: "private-canary", Errors: map[string]string{"private-canary": "private-canary"}},
	} {
		if strings.Contains(safeError(err), "private-canary") {
			t.Error("sensitive diagnostic escaped")
		}
	}
}

func TestNoSecretInInstallerArguments(t *testing.T) {
	n := newMachine(1)
	answer := n.answer("hash-value", "public-key")
	if strings.Contains(answer, n.password) || !strings.Contains(answer, `root-password-hashed = "hash-value"`) {
		t.Error("installer must receive a hash only")
	}
	for _, arg := range n.links(3) {
		if strings.Contains(arg, n.password) || strings.Contains(arg, "0.0.0.0:") {
			t.Errorf("unsafe network argument")
		}
	}
	for _, profile := range []string{"single", "cluster", "ceph"} {
		steps := scenarios(profile)
		if steps[0].name != "install" || steps[len(steps)-1].name != "cleanup" {
			t.Errorf("%s lacks a lifecycle boundary", profile)
		}
	}
}

func TestReportDoesNotReplaceFiles(t *testing.T) {
	r := inventoryReport(t)
	for _, s := range scenarios("single") {
		r.begin(s.name)
		r.observe("GET", "/api2/json/version", passed)
		r.finish(true)
	}
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/input", data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := verify("../generate/schema.json", dir+"/input", "single", dir+"/output"); err != nil {
		t.Fatal(err)
	}
	if err := verify("../generate/schema.json", dir+"/input", "single", dir+"/output"); err == nil {
		t.Error("overwrote an earlier report")
	}
}

func TestUnrecognizedRouteFailsClosed(t *testing.T) {
	r := inventoryReport(t)
	r.begin("install")
	r.observe("GET", "/api2/json/version", passed)
	r.observe("GET", "/api2/json/private-canary", readPassed)
	r.finish(true)
	if r.Stages[0].Passed {
		t.Fatal("unknown route counted as validated")
	}
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("private-canary")) {
		t.Error("unexpected route included in report")
	}
	count, complete, err := validate(inventoryReport(t), data)
	if err != nil || complete || count != 0 {
		t.Errorf("failed stage evidence = %d, %t, %v", count, complete, err)
	}
}

func TestReadinessCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	err := eventually(ctx, time.Minute, func(context.Context) (bool, error) {
		calls++
		cancel()
		return false, nil
	})
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Errorf("polling = %v after %d calls", err, calls)
	}
}

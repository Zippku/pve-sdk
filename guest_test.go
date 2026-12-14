package pve_test

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	pve "github.com/Zippku/pve-sdk"
)

func TestGuestCommandError(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/ping") {
			io.WriteString(w, `{"data":{"result":null}}`)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/get-time") {
			io.WriteString(w, `{"data":{"result":1797204581000000001}}`)
			return
		}
		io.WriteString(w, `{"data":{"result":{"error":{"class":"GenericError","desc":"private-canary"}}}}`)
	}, pve.Config{})
	agent := c.Node("n1").VM(101).Agent()
	for _, call := range []func() (pve.Object, error){
		func() (pve.Object, error) { return agent.SuspendDisk(t.Context()) },
		func() (pve.Object, error) {
			return agent.Command(t.Context(), pve.GuestAgentCommandParams{Command: "suspend-disk"})
		},
	} {
		body, err := call()
		if e, ok := errors.AsType[*pve.GuestAgentError](err); !ok || e.Class != "GenericError" || e.Description != "private-canary" {
			t.Fatalf("missing guest diagnostics: %v", err)
		}
		if strings.Contains(err.Error(), "private-canary") || !strings.Contains(string(body["result"]), "GenericError") {
			t.Error("diagnostics lost or leaked")
		}
	}
	if v, err := agent.Ping(t.Context()); err != nil || string(v["result"]) != "null" {
		t.Errorf("ping: %s, %v", v["result"], err)
	}
	if v, err := agent.GetTime(t.Context()); err != nil || string(v["result"]) != "1797204581000000001" {
		t.Errorf("guest time: %s, %v", v["result"], err)
	}
}

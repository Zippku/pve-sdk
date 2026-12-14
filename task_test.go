package pve_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	pve "github.com/Zippku/pve-sdk"
)

const upid = "UPID:pve4:00002F9D:000DC5EA:57500527:vzcreate:602:root@pam:"

func TestWorkerLifecycle(t *testing.T) {
	var calls atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/proxy/api2/json/nodes/pve4/tasks/"+upid+"/status" {
			t.Errorf("polling wrong worker: %s", r.URL)
		}
		if calls.Add(1) == 1 {
			fmt.Fprintf(w, `{"data":{"status":"running","upid":%q}}`, upid)
			return
		}
		fmt.Fprintf(w, `{"data":{"status":"stopped","upid":%q,"exitstatus":"OK"}}`, upid)
	}, pve.Config{})
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	status, err := c.Node("pve4").Task(upid).Wait(ctx, time.Millisecond)
	if err != nil || status.UPID != upid || calls.Load() != 2 {
		t.Errorf("Wait = %+v, %v after %d polls", status, err, calls.Load())
	}
}

func TestWaitRejectsUnrelatedStatus(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"missing", `{"data":{"status":"stopped","exitstatus":"OK"}}`},
		{"wrong", `{"data":{"upid":"other","status":"stopped","exitstatus":"OK"}}`},
		{"running", `{"data":{"upid":"other","status":"running"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) > 1 {
					fmt.Fprintf(w, `{"data":{"upid":%q,"status":"stopped","exitstatus":"OK"}}`, upid)
					return
				}
				io.WriteString(w, tc.body)
			}, pve.Config{})
			status, err := c.Node("pve4").Task(upid).Wait(t.Context(), time.Millisecond)
			if err == nil || status.UPID != "" || calls.Load() != 1 {
				t.Errorf("Wait = %+v, %v after %d polls, want error on first response", status, err, calls.Load())
			}
		})
	}
}

func TestTaskResults(t *testing.T) {
	const longID = "UPID:pve-2:12345678:123456789:1234abcd:vzdump::user@pve!backup:"
	for _, tc := range []struct {
		name    string
		state   string
		exit    string
		failure bool
		invalid bool
	}{
		{name: "warning", state: "stopped", exit: "WARNINGS: 2"},
		{name: "storageFull", state: "stopped", exit: "no space left", failure: true},
		{name: "invalidWarning", state: "stopped", exit: "WARNINGS: unknown", failure: true},
		{name: "unknownState", state: "other", invalid: true},
		{name: "missingExit", state: "stopped", invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/proxy/api2/json/nodes/pve-2/tasks/"+longID+"/status" {
					t.Errorf("wrong node or UPID: %s", r.URL)
				}
				fmt.Fprintf(w, `{"data":{"upid":%q,"status":%q,"exitstatus":%q}}`, longID, tc.state, tc.exit)
			}, pve.Config{})
			status, err := c.Wait(t.Context(), longID)
			var taskErr *pve.TaskError
			if (err != nil) != (tc.invalid || tc.failure) || errors.As(err, &taskErr) != tc.failure {
				t.Fatalf("Wait = %+v, %v", status, err)
			}
			if tc.failure && (taskErr.UPID != longID || taskErr.ExitStatus != tc.exit) {
				t.Errorf("error lost worker information: %v", err)
			}
			if tc.failure && (strings.Contains(err.Error(), longID) || strings.Contains(err.Error(), tc.exit)) {
				t.Error("task error exposed worker details")
			}
			if !tc.invalid && (status.ExitStatus == nil || *status.ExitStatus != tc.exit) {
				t.Errorf("unexpected final status: %+v", status)
			}
		})
	}
}

func TestTaskCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var calls atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" {
			t.Errorf("unexpected %s while canceling wait", r.Method)
		}
		cancel()
		<-r.Context().Done()
	}, pve.Config{})
	if _, err := c.Wait(t.Context(), "UPID:node:invalid"); err == nil {
		t.Error("accepted malformed task ID")
	}
	if _, err := c.Node("pve4").Task(upid).Wait(t.Context(), 0); err == nil {
		t.Error("accepted nonpositive interval")
	}
	if _, err := c.Wait(ctx, upid); !errors.Is(err, context.Canceled) || calls.Load() != 1 {
		t.Errorf("Wait error = %v, calls = %d, want canceled and one GET", err, calls.Load())
	}
}

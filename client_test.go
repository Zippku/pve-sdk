package pve_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	pve "github.com/Zippku/pve-sdk"
)

func testClient(t *testing.T, handler http.HandlerFunc, cfg pve.Config) *pve.Client {
	t.Helper()
	s := httptest.NewTLSServer(handler)
	t.Cleanup(s.Close)
	cfg.HTTPClient = s.Client()
	c, err := pve.New(s.URL+"/proxy/api2/json/", cfg)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestTokenInventory(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.RequestURI() != "/proxy/api2/json/cluster/resources?type=vm" {
			t.Errorf("inventory request = %s %s", r.Method, r.URL)
		}
		if r.Header.Get("Authorization") != "PVEAPIToken=billing@pve!reader=secret" || r.Header.Get("Cookie") != "" || r.Header.Get("CSRFPreventionToken") != "" {
			t.Error("expected token authentication only")
		}
		io.WriteString(w, `{"data":[{"type":"qemu","id":"qemu/101","vmid":"101","cpu":"0.5","maxmem":8589934592,"template":0,"future":9223372036854775807},{"type":"lxc","id":"lxc/102","vmid":102,"template":"yes"}]}`)
	}, pve.Config{TokenID: "billing@pve!reader", TokenSecret: "secret"})
	items, err := c.Cluster().Resources(t.Context(), &pve.ClusterResourcesParams{Type: new("vm")})
	if err != nil || len(items) != 2 {
		t.Fatalf("Resources = %v, %v", items, err)
	}
	a, b := items[0], items[1]
	if a.ID != "qemu/101" || *a.VMID != 101 || *a.CPU != .5 || *a.MaxMem != 8589934592 || *a.Template || a.Name != nil || !*b.Template {
		t.Errorf("unexpected inventory: %+v", items)
	}
	if got := string(a.Extra["future"]); got != "9223372036854775807" {
		t.Errorf("future property = %q, want exact integer", got)
	}
	if _, err := c.Access().CreateTicket(t.Context(), pve.AccessCreateTicketParams{}); err == nil {
		t.Error("CreateTicket accepted API token")
	}
}

func TestChallengeRenewAndWrite(t *testing.T) {
	const challenge = "PVE:!tfa!%7B%22totp%22%3Atrue%7D:ABC::sig+="
	const initial = "PVE:staff@pve:123::a+b/="
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/proxy/api2/json/access/ticket" {
			if r.Method != "POST" || r.FormValue("username") != "staff@pve" || r.Header.Get("Cookie") != "" {
				t.Error("login must be an anonymous POST for staff@pve")
			}
			switch r.FormValue("password") {
			case "p+&= w":
				fmt.Fprintf(w, `{"data":{"NeedTFA":1,"username":"staff@pve","ticket":%q}}`, challenge)
			case "totp:123456":
				if r.FormValue("tfa-challenge") != challenge || r.Form.Has("otp") {
					t.Error("incorrect second-factor fields")
				}
				fmt.Fprintf(w, `{"data":{"username":"staff@pve","ticket":%q,"CSRFPreventionToken":"first"}}`, initial)
			case initial:
				io.WriteString(w, `{"data":{"username":"staff@pve","ticket":"renewed","CSRFPreventionToken":"new"}}`)
			default:
				w.WriteHeader(http.StatusUnauthorized)
			}
			return
		}
		cookie, err := r.Cookie("PVEAuthCookie")
		if err != nil {
			t.Error(err)
			return
		}
		csrf := r.Header.Get("CSRFPreventionToken")
		switch r.Method {
		case "GET":
			if cookie.Value != url.QueryEscape(initial) || csrf != "" || r.URL.Path != "/proxy/api2/json/" {
				t.Error("original session changed or sent CSRF on GET")
			}
			io.WriteString(w, `{"data":[{"subdir":"version"}]}`)
		case "DELETE":
			if cookie.Value != "renewed" || csrf != "new" || r.ContentLength != 0 || r.URL.RequestURI() != "/proxy/api2/json/nodes/n1/qemu/101?purge=0" {
				t.Errorf("unexpected renewed request: %s", r.URL)
			}
			io.WriteString(w, `{"data":"worker"}`)
		default:
			t.Errorf("unexpected method %s", r.Method)
		}
	}, pve.Config{})
	ctx := t.Context()
	_, err := c.Login(ctx, pve.AccessCreateTicketParams{Username: "staff@pve", Password: "p+&= w"})
	var needed *pve.TFAChallenge
	if !errors.As(err, &needed) || needed.Ticket != challenge || strings.Contains(err.Error(), challenge) {
		t.Fatalf("expected private TFA challenge, got %v", err)
	}
	session, err := c.Login(ctx, pve.AccessCreateTicketParams{
		Username: needed.Username, Password: "totp:123456", TFAChallenge: &needed.Ticket,
	})
	if err != nil {
		t.Fatal(err)
	}
	renewed, err := session.Renew(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := renewed.Node("n1").VM(101).Delete(ctx, &pve.VMDeleteParams{Purge: new(false)}); err != nil || got != "worker" {
		t.Errorf("Delete = %q, %v", got, err)
	}
	if got, err := session.Index(ctx); err != nil || len(got) != 1 || got[0].Subdir != "version" {
		t.Errorf("Index = %v, %v", got, err)
	}
}

func TestVMConfiguration(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/proxy/api2/json/nodes/node-1/qemu/120/config" {
			t.Errorf("config path = %s", r.URL.Path)
		}
		if r.Method == "GET" {
			io.WriteString(w, `{"data":{"digest":"abbc","net1":"virtio,bridge=vmbr0","scsi10":"local:vm-120-disk-0","numa":true,"numa0":"cpus=0","memory":4096,"new-option":5}}`)
			return
		}
		var got map[string]string
		if err := json.UnmarshalRead(r.Body, &got); err != nil {
			t.Error(err)
		}
		want := map[string]string{
			"digest": "abbc", "net1": "virtio,bridge=vmbr0", "scsi10": "local:vm-120-disk-0",
			"numa": "1", "numa0": "cpus=0", "onboot": "0", "cores": "0", "description": "",
		}
		if r.Method != "PUT" || r.Header.Get("Content-Type") != "application/json" || !reflect.DeepEqual(got, want) {
			t.Errorf("update = %s %v, want PUT %v", r.Method, got, want)
		}
		io.WriteString(w, `{"data":null}`)
	}, pve.Config{})
	vm := c.Node("node-1").VM(120)
	config, err := vm.Config(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if config.Memory == nil || *config.Memory != "4096" || string(config.Extra["new-option"]) != "5" {
		t.Errorf("unexpected config: %+v", config)
	}
	if err := vm.UpdateConfig(t.Context(), &pve.VMUpdateConfigParams{
		Digest: &config.Digest, Net: config.Net, SCSI: config.SCSI, NUMA: config.NUMA,
		NUMANodes: config.NUMANodes, OnBoot: new(false), Cores: new(0), Description: new(""),
	}); err != nil {
		t.Fatal(err)
	}
}

func TestContainerAndRepeatedParameters(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		switch r.URL.Path {
		case "/proxy/api2/json/nodes/pve4/lxc":
			want := url.Values{"vmid": {"601"}, "ostemplate": {"local:vztmpl/debian.tar.zst"}, "net0": {"name=eth0,bridge=vmbr0"}}
			if !reflect.DeepEqual(r.PostForm, want) {
				t.Errorf("CreateContainer = %v, want %v", r.PostForm, want)
			}
			fmt.Fprintf(w, `{"data":%q}`, upid)
		case "/proxy/api2/json/nodes/pve4/qemu/602/agent/exec":
			if got := r.PostForm["command"]; !reflect.DeepEqual(got, []string{"hostname", "--fqdn"}) {
				t.Errorf("command = %v, want ordered repeated values", got)
			}
			io.WriteString(w, `{"data":{"pid":"81"}}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}, pve.Config{})
	node := c.Node("pve4")
	id, err := node.CreateContainer(t.Context(), pve.NodeCreateContainerParams{
		VMID: 601, OSTemplate: "local:vztmpl/debian.tar.zst", Net: map[int]string{0: "name=eth0,bridge=vmbr0"},
	})
	if err != nil || id != upid {
		t.Errorf("CreateContainer = %q, %v", id, err)
	}
	result, err := node.VM(602).Agent().Exec(t.Context(), pve.GuestAgentExecParams{Command: []string{"hostname", "--fqdn"}})
	if err != nil || result.PID != 81 {
		t.Errorf("Exec = %+v, %v", result, err)
	}
}

func TestPathEscapingAndMetadata(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.EscapedPath() {
		case "/proxy/api2/json/nodes/node-1/storage/local/content/local:iso%2Frescue%20%231.iso":
			io.WriteString(w, `{"data":{"path":"/images/rescue.iso","size":"9123456789"}}`)
		case "/proxy/api2/json/nodes/node-1/tasks":
			if r.URL.Query().Get("start") != "5" {
				t.Error("missing page offset")
			}
			io.WriteString(w, `{"data":[{"upid":"entry"}],"total":"9","changes":["pending"]}`)
		default:
			t.Errorf("unexpected URI %s", r.RequestURI)
		}
	}, pve.Config{})
	volume, err := c.Node("node-1").Storage("local").Volume(t.Context(), "local:iso/rescue #1.iso")
	if err != nil || volume.Size != 9123456789 {
		t.Errorf("Volume = %+v, %v", volume, err)
	}
	var tasks []pve.NodeTasksItem
	meta, err := c.Do(t.Context(), "GET", "/nodes/node-1/tasks", url.Values{"start": {"5"}}, &tasks)
	if err != nil || meta.Total == nil || *meta.Total != 9 || string(meta.Changes) != `["pending"]` || len(tasks) != 1 || tasks[0].UPID != "entry" {
		t.Errorf("Do = %+v, %v, tasks = %+v", meta, err, tasks)
	}
}

func TestResponseErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		code int
		body string
		api  bool
	}{
		{name: "fieldErrors", code: 400, body: `{"errors":{"vmid":"taken"},"message":"sensitive"}`, api: true},
		{name: "proxy", code: 502, body: `<h1>sensitive</h1>`, api: true},
		{name: "fieldErrorsOnSuccess", code: 200, body: `{"data":null,"errors":{"vmid":"taken"}}`, api: true},
		{name: "invalidJSON", code: 200, body: `{"data":`},
		{name: "missingData", code: 200, body: `{}`},
		{name: "trailingData", code: 200, body: `{"data":{}}{}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.code)
				io.WriteString(w, tc.body)
			}, pve.Config{})
			_, err := c.Version(t.Context())
			var apiErr *pve.APIError
			if err == nil || errors.As(err, &apiErr) != tc.api || strings.Contains(err.Error(), "sensitive") {
				t.Fatalf("Version error = %v, want API error: %v", err, tc.api)
			}
			if tc.api && apiErr.StatusCode != tc.code {
				t.Errorf("HTTP status = %d, want %d", apiErr.StatusCode, tc.code)
			}
			if tc.code == 400 && (apiErr.Errors["vmid"] != "taken" || apiErr.Message != "sensitive") {
				t.Errorf("missing diagnostics: %+v", *apiErr)
			}
			if tc.code == 502 && apiErr.Message != "Bad Gateway" {
				t.Errorf("missing HTTP reason: %q", apiErr.Message)
			}
		})
	}
}

func TestLocalValidation(t *testing.T) {
	for _, endpoint := range []string{"http://host", "https://user@host", "https://host?key=secret", "https://host/#fragment", "missing-scheme"} {
		if _, err := pve.New(endpoint, pve.Config{}); err == nil {
			t.Errorf("New(%q) accepted invalid endpoint", endpoint)
		}
	}
	for _, cfg := range []pve.Config{
		{TokenID: "staff@pve!id"}, {TokenSecret: "secret"}, {TokenID: "staff", TokenSecret: "secret"},
		{TokenID: "staff@pve!id", TokenSecret: "secret", Ticket: "ticket"}, {CSRFPreventionToken: "csrf"},
	} {
		if _, err := pve.New("https://pve.example", cfg); err == nil {
			t.Error("New accepted incomplete or mixed credentials")
		}
	}
	reject := func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("invalid request reached server: %s", r.URL)
	}
	c := testClient(t, reject, pve.Config{Ticket: "read-only"})
	ctx := t.Context()
	for _, path := range []string{"", "//host", "https://host", "/a?b", "/a/%2e%2e/b", "/a%2F..", "/bad%"} {
		if _, err := c.Do(ctx, "GET", path, nil, nil); err == nil {
			t.Errorf("Do accepted path %q", path)
		}
	}
	if _, err := c.Node("../admin").VM(101).Status(ctx); err == nil {
		t.Error("Status accepted invalid node")
	}
	if _, err := c.Node("n1").VM(101).Start(ctx, nil); err == nil {
		t.Error("Start accepted ticket without CSRF")
	}
	c = testClient(t, reject, pve.Config{TokenID: "user@pve!api", TokenSecret: "secret"})
	for _, dst := range []any{42, (*string)(nil)} {
		if _, err := c.Do(ctx, "POST", "/nodes/n1/qemu", nil, dst); err == nil {
			t.Errorf("Do accepted destination %T before submitting a write", dst)
		}
	}
	if _, err := c.Node("n1").VM(101).Agent().Exec(ctx, pve.GuestAgentExecParams{}); err == nil {
		t.Error("Exec accepted empty command")
	}
	if _, err := c.Node("n1").CreateVM(ctx, pve.NodeCreateVMParams{VMID: 101, Net: map[int]string{-1: "bad"}}); err == nil {
		t.Error("CreateVM accepted negative index")
	}
}

func TestRedirectAndCancellation(t *testing.T) {
	var calls atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
	}, pve.Config{TokenID: "staff@pve!id", TokenSecret: "secret"})
	_, err := c.Version(t.Context())
	var apiErr *pve.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 307 || calls.Load() != 1 {
		t.Errorf("redirect error = %v, requests = %d, want 307 and one request", err, calls.Load())
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = c.Do(ctx, "GET", "/version", url.Values{"ticket": {"sensitive"}}, nil)
	if !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "sensitive") {
		t.Errorf("canceled request returned %v", err)
	}
}

func TestConcurrentScopes(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(r.URL.Path, "/")
		fmt.Fprintf(w, `{"data":{"status":"running","vmid":%s}}`, parts[7])
	}, pve.Config{})
	node := c.Node("n1")
	var wg sync.WaitGroup
	for id := 100; id < 112; id++ {
		wg.Go(func() {
			status, err := node.VM(id).Status(t.Context())
			if err != nil || status.VMID != id {
				t.Errorf("VM(%d).Status = %+v, %v", id, status, err)
			}
		})
	}
	wg.Wait()
}

func TestProvisionFromTemplate(t *testing.T) {
	var calls atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.Method + " " + r.URL.Path {
		case "GET /proxy/api2/json/cluster/nextid":
			io.WriteString(w, `{"data":"403"}`)
		case "POST /proxy/api2/json/nodes/n1/qemu/9000/clone":
			if r.FormValue("newid") != "403" || r.FormValue("full") != "1" || r.FormValue("name") != "web-01" {
				t.Errorf("clone params = %v", r.PostForm)
			}
			io.WriteString(w, `{"data":"UPID:n1:00002F9D:000DC5EA:57500527:qmclone:9000:ops@pve:"}`)
		case "GET /proxy/api2/json/nodes/n1/tasks/UPID:n1:00002F9D:000DC5EA:57500527:qmclone:9000:ops@pve:/status":
			io.WriteString(w, `{"data":{"upid":"UPID:n1:00002F9D:000DC5EA:57500527:qmclone:9000:ops@pve:","status":"stopped","exitstatus":"OK"}}`)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
	}, pve.Config{TokenID: "ops@pve!deploy", TokenSecret: "secret"})
	ctx := t.Context()
	id, err := c.Cluster().NextID(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	worker, err := c.Node("n1").VM(9000).Clone(ctx, pve.VMCloneParams{NewID: id, Full: new(true), Name: new("web-01")})
	if err != nil {
		t.Fatal(err)
	}
	status, err := c.Wait(ctx, worker)
	if err != nil || status.Status != "stopped" || calls.Load() != 3 {
		t.Errorf("clone status = %+v, %v, calls = %d", status, err, calls.Load())
	}
}

func TestInvalidScalars(t *testing.T) {
	for _, body := range []string{`{"data":{"vmid":"null"}}`, `{"data":{"template":2}}`, `{"data":{"vmid":"9223372036854775808"}}`} {
		c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, body)
		}, pve.Config{})
		if _, err := c.Node("n1").VM(100).Status(t.Context()); err == nil {
			t.Errorf("accepted invalid status: %s", body)
		}
	}
}

func TestCloudInitKeyEncoding(t *testing.T) {
	const keys = "ssh-ed25519 A+B/C= user%one\nssh-ed25519 D= two"
	const encoded = "ssh-ed25519%20A%2BB%2FC%3D%20user%25one%0Assh-ed25519%20D%3D%20two"
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "GET":
			fmt.Fprintf(w, `{"data":{"sshkeys":%q}}`, encoded)
		case strings.HasSuffix(r.URL.Path, "/lxc"):
			if got := r.FormValue("ssh-public-keys"); got != keys {
				t.Errorf("container keys = %q, want raw text", got)
			}
			fmt.Fprintf(w, `{"data":%q}`, upid)
		default:
			if got := r.FormValue("sshkeys"); got != encoded {
				t.Errorf("VM keys = %q, want %q", got, encoded)
			}
			io.WriteString(w, `{"data":null}`)
		}
	}, pve.Config{})
	node := c.Node("pve4")
	vm := node.VM(101)
	cfg, err := vm.Config(t.Context(), nil)
	if err != nil || cfg.SSHKeys == nil || *cfg.SSHKeys != keys {
		t.Fatalf("VM keys = %v, %v", cfg.SSHKeys, err)
	}
	if err := vm.UpdateConfig(t.Context(), &pve.VMUpdateConfigParams{SSHKeys: cfg.SSHKeys}); err != nil {
		t.Fatal(err)
	}
	if _, err := node.CreateContainer(t.Context(), pve.NodeCreateContainerParams{VMID: 602, OSTemplate: "local:vztmpl/os.tar.zst", SSHPublicKeys: cfg.SSHKeys}); err != nil {
		t.Fatal(err)
	}
}

func TestEmptyListElements(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		var data struct {
			Command []string `json:"command"`
		}
		if err := json.UnmarshalRead(r.Body, &data); err != nil {
			t.Error(err)
		}
		if !reflect.DeepEqual(data.Command, []string{"printf", "[%s]", ""}) {
			t.Errorf("command = %q, want empty final argument", data.Command)
		}
		io.WriteString(w, `{"data":{"pid":1}}`)
	}, pve.Config{})
	_, err := c.Node("n1").VM(100).Agent().Exec(t.Context(), pve.GuestAgentExecParams{Command: []string{"printf", "[%s]", ""}})
	if err != nil {
		t.Fatal(err)
	}
}

func TestExplicitListValues(t *testing.T) {
	for _, list := range [][]string{{}, {"0"}} {
		c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			var fields map[string][]string
			if err := json.UnmarshalRead(r.Body, &fields); err != nil {
				t.Error(err)
			}
			want := map[string][]string{"mailto": list, "mailto-user": {"operator@pve"}}
			if !reflect.DeepEqual(fields, want) {
				t.Errorf("notification fields = %#v, want %#v", fields, want)
			}
			io.WriteString(w, `{"data":null}`)
		}, pve.Config{})
		err := c.Cluster().Notifications().UpdateEndpointsSendmailByName(t.Context(), "alerts", &pve.NotificationsUpdateEndpointsSendmailByNameParams{
			Mailto: list, MailtoUser: []string{"operator@pve"},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestKeyedMigrationResults(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"data":{"running":1,"allowed_nodes":["pve3"],"not_allowed_nodes":{
			"pve2":{"unavailable_storages":["data"],"blocking-ha-resources":[{"sid":"vm:101","cause":"affinity"}],"extra-rule":false}
		}}}`)
	}, pve.Config{})
	result, err := c.Node("pve1").VM(101).MigrationPreconditions(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	blocked := result.NotAllowedNodes["pve2"]
	if !reflect.DeepEqual(blocked.UnavailableStorages, []string{"data"}) || len(blocked.BlockingHAResources) != 1 || blocked.BlockingHAResources[0].SID != "vm:101" || string(blocked.Extra["extra-rule"]) != "false" {
		t.Errorf("migration constraints = %+v", blocked)
	}
}

func TestBulkGuestSelection(t *testing.T) {
	for _, tc := range []struct {
		name        string
		vms         []int64
		contentType string
		body        string
	}{
		{name: "all", contentType: "application/x-www-form-urlencoded"},
		{name: "none", vms: []int64{}, contentType: "application/json", body: `{"vms":[]}`},
		{name: "selected", vms: []int64{102, 101}, contentType: "application/x-www-form-urlencoded", body: "vms=102&vms=101"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
				}
				if got := r.Header.Get("Content-Type"); got != tc.contentType || string(body) != tc.body {
					t.Errorf("guest filter = %s %q, want %s %q", got, body, tc.contentType, tc.body)
				}
				fmt.Fprintf(w, `{"data":%q}`, upid)
			}, pve.Config{})
			id, err := c.Cluster().BulkActionGuestShutdown(t.Context(), &pve.ClusterBulkActionGuestShutdownParams{VMs: tc.vms})
			if err != nil || id != upid {
				t.Errorf("BulkActionGuestShutdown = %q, %v", id, err)
			}
		})
	}
}

func TestDelayedWorkerCompletion(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("background_delay") != "3" && r.FormValue("delay") != "3" {
			t.Error("request did not specify a completion delay")
		}
		io.WriteString(w, `{"data":null}`)
	}, pve.Config{})
	node := c.Node("pve4")
	id, err := node.VM(100).UpdateConfigAsync(t.Context(), &pve.VMUpdateConfigAsyncParams{BackgroundDelay: new(int64(3)), Cores: new(4)})
	if err != nil || id != "" {
		t.Errorf("completed config update = %q, %v, want empty UPID", id, err)
	}
	id, err = node.Storage("local").DeleteVolume(t.Context(), "local:iso/old.iso", &pve.NodeStorageDeleteVolumeParams{Delay: new(int64(3))})
	if err != nil || id != "" {
		t.Errorf("completed deletion = %q, %v, want empty UPID", id, err)
	}
}

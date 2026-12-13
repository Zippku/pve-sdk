package pve_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	pve "github.com/Zippku/pve-sdk"
)

func TestUpload(t *testing.T) {
	const image = "iso\x00data\r\n"
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength <= int64(len(image)) || len(r.TransferEncoding) != 0 || r.URL.Path != "/proxy/api2/json/nodes/pve4/storage/local/upload" {
			t.Errorf("upload framing: length %d, transfer %v, URL %s", r.ContentLength, r.TransferEncoding, r.URL)
		}
		if r.Header.Get("Authorization") != "PVEAPIToken=ops@pve!upload=secret" {
			t.Error("upload missing API token")
		}
		reader, err := r.MultipartReader()
		if err != nil {
			t.Error(err)
			return
		}
		var parts []string
		for {
			p, err := reader.NextPart()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Error(err)
				return
			}
			data, err := io.ReadAll(p)
			if err != nil {
				t.Error(err)
				return
			}
			parts = append(parts, p.FormName()+":"+p.FileName()+":"+string(data))
		}
		want := []string{"content::iso", "checksum-algorithm::sha256", "checksum::abc", "filename:boot.iso:" + image}
		if !reflect.DeepEqual(parts, want) {
			t.Errorf("parts = %q, want %q", parts, want)
		}
		fmt.Fprintf(w, `{"data":%q}`, upid)
	}, pve.Config{TokenID: "ops@pve!upload", TokenSecret: "secret"})
	reader := strings.NewReader(image + "trailer")
	params := pve.UploadParams{Content: "iso", Filename: "boot.iso", Size: int64(len(image)), ChecksumAlgorithm: "sha256", Checksum: "abc"}
	id, err := c.Node("pve4").Storage("local").Upload(t.Context(), params, reader)
	if err != nil || id != upid || reader.Len() != len("trailer") {
		t.Errorf("Upload = %q, %v, bytes left = %d", id, err, reader.Len())
	}
}

func TestUploadInvalidInput(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil {
			t.Error(err)
			return
		}
		data, err := io.ReadAll(r.Body)
		if err == nil || bytes.Contains(data, []byte("--"+params["boundary"]+"--")) {
			t.Error("incomplete upload sent the closing boundary")
		}
	}, pve.Config{})
	for _, params := range []pve.UploadParams{
		{Content: "iso", Filename: "file.iso", Size: 5},
		{Content: "iso", Filename: "file.iso", Size: -1},
		{Content: "iso", Filename: "a\r\nb"},
		{Content: "iso", Filename: "file.iso", Checksum: "abc"},
	} {
		_, err := c.Node("n1").Storage("local").Upload(t.Context(), params, strings.NewReader("abc"))
		if err == nil {
			t.Errorf("Upload(%+v) accepted invalid input", params)
		}
		if params.Size == 5 && !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Errorf("short upload = %v, want unexpected EOF", err)
		}
	}
}

func TestStreams(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/file-restore/download"):
			if r.URL.Query().Get("filepath") != "ab+/=" || r.URL.Query().Get("volume") != "pbs:backup/vm/101" {
				t.Errorf("file query = %s", r.URL.RawQuery)
			}
			io.WriteString(w, "\x00binary\xff")
		case strings.HasSuffix(r.URL.Path, "/log"):
			if r.URL.RawQuery != "download=1" {
				t.Errorf("task log query = %s", r.URL.RawQuery)
			}
			io.WriteString(w, "TASK OK\n")
		case strings.HasSuffix(r.URL.Path, "/journal"):
			w.Header().Set("Content-Encoding", "gzip")
			gz := gzip.NewWriter(w)
			io.WriteString(gz, `{"data":["event"]}`)
			if err := gz.Close(); err != nil {
				t.Error(err)
			}
		default:
			t.Errorf("unknown stream %s", r.URL)
		}
	}, pve.Config{})
	node := c.Node("pve4")
	for _, tc := range []struct {
		name string
		open func(context.Context) (io.ReadCloser, error)
		want string
	}{
		{name: "log", open: node.Task(upid).DownloadLog, want: "TASK OK\n"},
		{name: "journal", open: func(ctx context.Context) (io.ReadCloser, error) {
			return node.Journal(ctx, nil)
		}, want: `{"data":["event"]}`},
		{name: "restore", open: func(ctx context.Context) (io.ReadCloser, error) {
			return node.Storage("pbs").FileRestoreDownload(ctx, pve.NodeStorageFileRestoreDownloadParams{Filepath: "ab+/=", Volume: "pbs:backup/vm/101"})
		}, want: "\x00binary\xff"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body, err := tc.open(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer body.Close()
			got, err := io.ReadAll(body)
			if err != nil || string(got) != tc.want {
				t.Errorf("stream = %q, %v, want %q", got, err, tc.want)
			}
		})
	}
}

func TestVNCWebSocket(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if _, err := r.Cookie("PVEAuthCookie"); err != nil || r.URL.Query().Get("vncticket") != "a=+/" {
			t.Error("missing session or invalid VNC ticket")
		}
		if r.URL.Query().Get("port") != "5901" {
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, `{"message":"permission denied"}`)
			return
		}
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"binary"}})
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.CloseNow()
		if err := conn.Write(r.Context(), websocket.MessageBinary, []byte("RFB 003.008\n")); err != nil {
			t.Error(err)
		}
	}, pve.Config{Ticket: "session"})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	vm := c.Node("n1").VM(100)
	conn, err := vm.VNCWebSocket(ctx, pve.VMVNCWebSocketParams{Port: 5901, VNCTicket: "a=+/"})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	kind, data, err := conn.Read(ctx)
	if err != nil || kind != websocket.MessageBinary || string(data) != "RFB 003.008\n" || conn.Subprotocol() != "binary" {
		t.Errorf("VNC greeting = %q, %v, %v", data, kind, err)
	}
	_, err = vm.VNCWebSocket(ctx, pve.VMVNCWebSocketParams{Port: 5902, VNCTicket: "a=+/"})
	var apiErr *pve.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 403 || apiErr.Message != "permission denied" {
		t.Errorf("rejected upgrade = %v", err)
	}
}

package pve

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"strings"

	"github.com/coder/websocket"
)

// UploadParams describes an ISO, container template, or import image.
type UploadParams struct {
	Content           string
	Filename          string
	Size              int64
	ChecksumAlgorithm string
	Checksum          string
}

type uploadReader struct{ io.LimitedReader }

func (r *uploadReader) Read(p []byte) (int, error) {
	n, err := r.LimitedReader.Read(p)
	if err == io.EOF && r.N > 0 {
		// Never send the closing multipart boundary for an incomplete image.
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

// Upload streams Size bytes from src and returns the worker UPID. It does not close src.
func (r NodeStorage) Upload(ctx context.Context, params UploadParams, src io.Reader) (string, error) {
	if src == nil || params.Size < 0 || params.Content == "" || params.Filename == "" || strings.ContainsAny(params.Filename, "\r\n\x00\"/\\") {
		return "", errors.New("pve: upload requires a reader, size, content and plain filename")
	}
	if (params.Checksum == "") != (params.ChecksumAlgorithm == "") {
		return "", errors.New("pve: provide both checksum and checksum algorithm")
	}
	upload := r.child("/upload")
	req, err := upload.newRequest(ctx, http.MethodPost, nil)
	if err != nil {
		return "", err
	}
	// pveproxy requires ordered fields, the file last, and a Content-Length.
	var framing bytes.Buffer
	w := multipart.NewWriter(&framing)
	if err := w.WriteField("content", params.Content); err != nil {
		return "", err
	}
	if params.Checksum != "" {
		if err := w.WriteField("checksum-algorithm", params.ChecksumAlgorithm); err != nil {
			return "", err
		}
		if err := w.WriteField("checksum", params.Checksum); err != nil {
			return "", err
		}
	}
	if _, err := w.CreateFormFile("filename", params.Filename); err != nil {
		return "", err
	}
	split := framing.Len()
	if err := w.Close(); err != nil {
		return "", err
	}
	if params.Size > math.MaxInt64-int64(framing.Len()) {
		return "", errors.New("pve: upload exceeds maximum content length")
	}
	header := bytes.NewReader(framing.Bytes()[:split])
	footer := bytes.NewReader(framing.Bytes()[split:])
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.ContentLength = int64(framing.Len()) + params.Size
	image := &uploadReader{io.LimitedReader{R: src, N: params.Size}}
	req.Body = io.NopCloser(io.MultiReader(header, image, footer))
	req.GetBody = nil
	var upid string
	_, err = upload.sendJSON(req, &upid)
	return upid, err
}

func (r route) stream(ctx context.Context, params any) (io.ReadCloser, error) {
	req, err := r.newRequest(ctx, http.MethodGet, params)
	if err != nil {
		return nil, err
	}
	resp, err := r.send(req)
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

func (r route) dial(ctx context.Context, params any) (*websocket.Conn, error) {
	req, err := r.newRequest(ctx, http.MethodGet, params)
	if err != nil {
		return nil, err
	}
	conn, resp, err := websocket.Dial(ctx, req.URL.String(), &websocket.DialOptions{
		HTTPClient:   r.client.http,
		HTTPHeader:   req.Header,
		Subprotocols: []string{"binary"},
	})
	if err != nil {
		if resp != nil && resp.StatusCode != http.StatusSwitchingProtocols {
			return nil, responseError(resp)
		}
		return nil, transportError("websocket", err)
	}
	const maxFrame = 128 << 10
	conn.SetReadLimit(maxFrame)
	return conn, nil
}

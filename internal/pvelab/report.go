//go:build linux && amd64

package main

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
)

type operation struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	State  string `json:"state"`
}

type stage struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
}

type report struct {
	Version    string      `json:"version"`
	SHA256     string      `json:"sha256"`
	Profile    string      `json:"profile"`
	Stages     []stage     `json:"stages"`
	Operations []operation `json:"operations"`
	mu         sync.Mutex
	active     map[int]string
	unknown    bool
}

const (
	unexercised = "not-exercised"
	passed      = "scenario-passed"
	readPassed  = "read-passed"
	attempted   = "attempted"
	rejected    = "expected-rejection"
)

func newReport(path, profile string) (*report, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	r := &report{Profile: profile}
	if err := json.Unmarshal(data, r); err != nil {
		return nil, err
	}
	if len(r.Operations) == 0 || r.Version == "" || len(r.SHA256) != 64 || !validProfile(profile) {
		return nil, errors.New("invalid inventory")
	}
	r.Profile = profile
	r.Stages = nil
	for i := range r.Operations {
		r.Operations[i].State = unexercised
	}
	return r, nil
}

func matches(pattern, path string) bool {
	for {
		key, rest, more := strings.Cut(pattern, "/")
		value, tail, next := strings.Cut(path, "/")
		if more != next || (key != value && (!strings.HasPrefix(key, "{") || value == "")) {
			return false
		}
		if !more {
			return true
		}
		pattern, path = rest, tail
	}
}

func (r *report) begin(name string) {
	r.Stages = append(r.Stages, stage{Name: name})
	r.active = make(map[int]string)
}

func (r *report) observe(method, path, state string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	path = strings.TrimPrefix(path, "/api2/json")
	if path == "/" && method == http.MethodGet {
		return
	}
	best, score := -1, -1
	for i, op := range r.Operations {
		if method != op.Method || !matches(op.Path, path) {
			continue
		}
		specificity := strings.Count(op.Path, "/") - strings.Count(op.Path, "{")
		if specificity > score {
			best, score = i, specificity
		}
	}
	if best < 0 {
		r.unknown = true
		return
	}
	if prev := r.active[best]; prev == "" || prev == attempted || state == passed {
		r.active[best] = state
	}
}

func (r *report) finish(success bool) {
	r.Stages[len(r.Stages)-1].Passed = success && !r.unknown
	for index, state := range r.active {
		op := &r.Operations[index]
		if success && state != attempted && !r.unknown && op.State != passed && (op.State != readPassed || state == passed) {
			op.State = state
		} else if op.State == unexercised {
			op.State = attempted
		}
	}
}

func (r *report) save() error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := os.WriteFile("/out/report.tmp", data, 0o600); err != nil {
		return err
	}
	if err := os.Chmod("/out/report.tmp", 0o644); err != nil {
		return err
	}
	return os.Rename("/out/report.tmp", "/out/report.json")
}

// Only export canonical operation templates and a closed set of scenario states.
func validate(r *report, data []byte) (int, bool, error) {
	var got report
	if err := json.Unmarshal(data, &got, json.RejectUnknownMembers(true)); err != nil {
		return 0, false, err
	}
	steps := scenarios(r.Profile)
	if got.Version != r.Version || got.SHA256 != r.SHA256 || got.Profile != r.Profile || len(got.Operations) != len(r.Operations) || len(got.Stages) > len(steps) {
		return 0, false, errors.New("wrong report inventory")
	}
	complete := len(got.Stages) == len(steps)
	for i, s := range got.Stages {
		if s.Name != steps[i].name {
			return 0, false, errors.New("unknown scenario")
		}
		complete = complete && s.Passed
	}
	r.Stages = got.Stages
	count := 0
	negative := 0
	for i, op := range got.Operations {
		if op.Method != r.Operations[i].Method || op.Path != r.Operations[i].Path {
			return 0, false, errors.New("unexpected operation")
		}
		switch op.State {
		case passed, readPassed:
			if op.State == readPassed && op.Method != http.MethodGet {
				return 0, false, errors.New("invalid read evidence")
			}
			count++
		case rejected:
			if !negativeCase(op) || r.Profile != "full" {
				return 0, false, errors.New("invalid rejection evidence")
			}
			negative++
		case attempted, unexercised:
		default:
			return 0, false, errors.New("unknown evidence state")
		}
		r.Operations[i].State = op.State
	}
	if r.Profile == "full" && count+negative != len(r.Operations) {
		complete = false
	}
	return count, complete && count > 0, nil
}

func verify(schema, path, profile, out string) error {
	r, err := newReport(schema, profile)
	if err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	const maxReportSize = 1 << 20
	data, err := io.ReadAll(io.LimitReader(f, maxReportSize+1))
	if err != nil {
		return err
	}
	if len(data) > maxReportSize {
		return errors.New("oversized report")
	}
	count, complete, err := validate(r, data)
	if err != nil {
		return err
	}
	clean, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if !bytes.Equal(data, clean) {
		return errors.New("non-canonical report")
	}
	dst, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = dst.Write(clean)
	if closeErr := dst.Close(); err != nil || closeErr != nil {
		return errors.Join(err, closeErr)
	}
	negative := 0
	for _, op := range r.Operations {
		if op.State == rejected {
			negative++
		}
	}
	fmt.Printf("%d/%d operations passed, %d expected rejections, complete=%t\n", count, len(r.Operations), negative, complete)
	if !complete {
		if len(r.Stages) == len(scenarios(profile)) {
			for _, op := range r.Operations {
				if op.State == unexercised || op.State == attempted {
					fmt.Println("Incomplete", op.Method, op.Path)
				}
			}
		}
		return errors.New("incomplete lab")
	}
	return nil
}

type meter struct {
	base   *http.Transport
	report *report
}

func (m *meter) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := m.base.RoundTrip(req)
	state := attempted
	if err == nil && (resp.StatusCode == 101 || resp.StatusCode >= 200 && resp.StatusCode < 300) {
		state = passed
		if req.Context().Value(readProbe{}) == true {
			state = readPassed
		}
	}
	m.report.observe(req.Method, req.URL.EscapedPath(), state)
	return resp, err
}

func (m *meter) CloseIdleConnections() { m.base.CloseIdleConnections() }

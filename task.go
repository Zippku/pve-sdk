package pve

import (
	"context"
	"errors"
	"io"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var (
	upidPattern   = regexp.MustCompile(`^UPID:([a-zA-Z0-9](?:[a-zA-Z0-9-]*[a-zA-Z0-9])?):[[:xdigit:]]{8}:[[:xdigit:]]{8,9}:[[:xdigit:]]{8}:[^:\s/]+:[^:\s/]*:[^:\s/]+:$`)
	warningStatus = regexp.MustCompile(`^WARNINGS: [0-9]+$`)
)

// TaskError retains the worker ID and server diagnostics for trusted callers.
type TaskError struct {
	UPID       string
	ExitStatus string
}

func (e *TaskError) Error() string {
	return "pve: task failed"
}

// Wait polls the UPID's originating node once per second until completion.
func (c *Client) Wait(ctx context.Context, upid string) (TaskStatusResult, error) {
	match := upidPattern.FindStringSubmatch(upid)
	if match == nil {
		return TaskStatusResult{}, errors.New("pve: invalid UPID")
	}
	return c.Node(match[1]).Task(upid).Wait(ctx, time.Second)
}

// Wait checks the worker's identity on every poll. Warnings are not failures.
// Canceling ctx stops polling, not the server task. Use Stop to request that.
func (r Task) Wait(ctx context.Context, interval time.Duration) (TaskStatusResult, error) {
	if interval <= 0 {
		return TaskStatusResult{}, errors.New("pve: poll interval must be positive")
	}
	upid := r.path[strings.LastIndexByte(r.path, '/')+1:]
	for {
		status, err := r.Status(ctx)
		if err != nil {
			return TaskStatusResult{}, err
		}
		if status.UPID == "" || url.PathEscape(status.UPID) != upid {
			return TaskStatusResult{}, errors.New("pve: missing or mismatched task ID in status response")
		}
		switch status.Status {
		case "stopped":
			if status.ExitStatus == nil || *status.ExitStatus == "" {
				return status, errors.New("pve: stopped task has no exit status")
			}
			exit := *status.ExitStatus
			if exit != "OK" && !warningStatus.MatchString(exit) {
				return status, &TaskError{UPID: status.UPID, ExitStatus: exit}
			}
			return status, nil
		case "running":
			select {
			case <-ctx.Done():
				return status, ctx.Err()
			case <-time.After(interval):
			}
		default:
			return status, errors.New("pve: unknown task status")
		}
	}
}

// DownloadLog returns the complete task log. The caller must close it.
func (r Task) DownloadLog(ctx context.Context) (io.ReadCloser, error) {
	return r.child("/log").stream(ctx, url.Values{"download": {"1"}})
}

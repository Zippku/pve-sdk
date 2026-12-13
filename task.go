package pve

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"time"
)

var (
	upidPattern   = regexp.MustCompile(`^UPID:([a-zA-Z0-9](?:[a-zA-Z0-9-]*[a-zA-Z0-9])?):[[:xdigit:]]{8}:[[:xdigit:]]{8,9}:[[:xdigit:]]{8}:[^:\s/]+:[^:\s/]*:[^:\s/]+:$`)
	warningStatus = regexp.MustCompile(`^WARNINGS: [0-9]+$`)
)

// TaskError describes a stopped worker whose exit status indicates failure.
type TaskError struct {
	UPID       string
	ExitStatus string
}

func (e *TaskError) Error() string {
	return fmt.Sprintf("pve: task %s: %s", e.UPID, e.ExitStatus)
}

// Wait polls the UPID's originating node once per second until completion.
func (c *Client) Wait(ctx context.Context, upid string) (TaskStatusResult, error) {
	match := upidPattern.FindStringSubmatch(upid)
	if match == nil {
		return TaskStatusResult{}, errors.New("pve: invalid UPID")
	}
	return c.Node(match[1]).Task(upid).Wait(ctx, time.Second)
}

// Wait checks immediately, then polls at interval. Warnings are not failures.
// Canceling ctx stops polling, not the server task. Use Stop to request that.
func (r Task) Wait(ctx context.Context, interval time.Duration) (TaskStatusResult, error) {
	if interval <= 0 {
		return TaskStatusResult{}, errors.New("pve: poll interval must be positive")
	}
	for {
		status, err := r.Status(ctx)
		if err != nil {
			return TaskStatusResult{}, err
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
			return status, fmt.Errorf("pve: unknown task status %q", status.Status)
		}
	}
}

// DownloadLog returns the complete task log. The caller must close it.
func (r Task) DownloadLog(ctx context.Context) (io.ReadCloser, error) {
	return r.child("/log").stream(ctx, url.Values{"download": {"1"}})
}

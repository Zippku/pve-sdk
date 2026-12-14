//go:build linux && amd64

// Command pvelab exercises disposable nested PVE installations.
package main

import (
	"context"
	"crypto/tls"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
	"time"

	pve "github.com/Zippku/pve-sdk"
)

const (
	installer    = "/media/pve.iso"
	installerSHA = "cc4fc97b9ac3a5712ad5b665195753571923a18e11f5c2ebb113fdc29a50bd36"
	vmID         = 8101
	ctID         = 8201
	cloneID      = 8102
	restoreID    = 8103
)

type lab struct {
	profile string
	nodes   []*machine
	remote  *machine
	client  *pve.Client
	report  *report
	step    string
}

func main() {
	debug.SetTraceback("none")
	syscall.Umask(0o077)
	if len(os.Args) == 6 && os.Args[1] == "verify" {
		if err := verify(os.Args[2], os.Args[3], os.Args[4], os.Args[5]); err != nil {
			fmt.Fprintln(os.Stderr, "Lab report rejected or run incomplete.")
			os.Exit(1)
		}
		return
	}
	if len(os.Args) != 2 || !validProfile(os.Args[1]) {
		fmt.Fprintln(os.Stderr, "Run through lab/run.sh.")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 52*time.Minute)
	defer cancel()
	if err := run(ctx, os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, "Lab stopped:", safeError(err))
		os.Exit(1)
	}
}

func validProfile(profile string) bool {
	return profile == "single" || profile == "cluster" || profile == "ceph" || profile == "full"
}

func run(ctx context.Context, profile string) error {
	interfaces, err := net.Interfaces()
	if err != nil || len(interfaces) != 1 || interfaces[0].Flags&net.FlagLoopback == 0 {
		return failure("network isolation required")
	}
	if err := os.Mkdir("/work/instances", 0o700); err != nil {
		return failure("fresh workspace required")
	}
	sum, err := checksum(installer)
	if err != nil || sum != installerSHA {
		return failure("installer integrity")
	}
	report, err := newReport("/media/schema.json", profile)
	if err != nil {
		return failure("invalid API inventory")
	}
	l := &lab{profile: profile, report: report}
	defer l.shutdown()
	for _, s := range scenarios(profile) {
		l.step = s.name
		fmt.Println("Running", s.name)
		l.report.begin(s.name)
		err := s.execute(ctx, l)
		if l.report.unknown && err == nil {
			err = failure("operation outside API inventory")
		}
		l.report.finish(err == nil)
		if writeErr := l.report.save(); writeErr != nil {
			return failure("write coverage")
		}
		if err != nil {
			fmt.Println("Failed at", l.step)
			for i, state := range l.report.active {
				if state == attempted {
					op := l.report.Operations[i]
					fmt.Println("Rejected", op.Method, op.Path)
				}
			}
			return err
		}
		fmt.Println("Passed", s.name)
	}
	return nil
}

type scenario struct {
	name    string
	execute func(context.Context, *lab) error
}

func scenarios(profile string) []scenario {
	steps := []scenario{{"install", provision}}
	if profile != "single" {
		steps = append(steps, scenario{"cluster", cluster})
	}
	steps = append(steps, scenario{"access", access}, scenario{"inventory", inventory},
		scenario{"policies", policies}, scenario{"notifications", notifications},
		scenario{"media", media}, scenario{"vm", virtualMachine}, scenario{"firewall", firewall},
		scenario{"snapshots", snapshots}, scenario{"backup", backup}, scenario{"container", container},
		scenario{"network", network}, scenario{"sdn", sdn})
	if profile != "single" {
		steps = append(steps, scenario{"migration", migrate}, scenario{"ha", highAvailability})
	}
	if profile == "ceph" || profile == "full" {
		steps = append(steps, scenario{"ceph", ceph})
	}
	if profile == "full" {
		steps = append(steps, fullScenarios()...)
	}
	steps = append(steps, scenario{"cleanup", cleanup})
	if profile == "full" {
		steps = append(steps, scenario{"retire", retire})
	}
	return steps
}

type failure string

func (e failure) Error() string { return string(e) }

func safeError(err error) string {
	if e, ok := errors.AsType[failure](err); ok {
		return e.Error()
	}
	if e, ok := errors.AsType[*pve.APIError](err); ok {
		return e.Error()
	}
	if _, ok := errors.AsType[*pve.TaskError](err); ok {
		return "worker failed"
	}
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return "certificate verification failed"
	}
	if _, ok := errors.AsType[*json.SemanticError](err); ok {
		return "API result type mismatch"
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return "deadline or cancellation"
	}
	return "transport, command or response error"
}

func eventually(ctx context.Context, limit time.Duration, check func(context.Context) (bool, error)) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	for {
		ok, err := check(ctx)
		if err != nil || ok {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

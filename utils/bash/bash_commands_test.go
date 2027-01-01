package bash

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestExecCmdFollowReturnsWhenChildExits(t *testing.T) {
	cmd := exec.Command("sh", "-c", "echo hello; exit 0")

	done := make(chan error, 1)
	go func() {
		done <- ExecCmdFollow(make(chan error, 1), context.Background(), cmd, nil)
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ExecCmdFollow did not return after child exited")
	}
}

func TestExecCmdFollowForwardsSignalAndWaitsForChildExit(t *testing.T) {
	readyFile := filepath.Join(t.TempDir(), "ready")
	script := fmt.Sprintf(
		`trap 'exit 0' INT; touch %s; while true; do sleep 0.1; done`,
		readyFile,
	)
	cmd := exec.Command("sh", "-c", script)

	done := make(chan error, 1)
	go func() {
		done <- ExecCmdFollow(make(chan error, 1), context.Background(), cmd, nil)
	}()

	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(readyFile); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("child did not start in time")
		}
		time.Sleep(10 * time.Millisecond)
	}

	if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
		t.Fatalf("failed to send SIGINT: %v", err)
	}

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ExecCmdFollow did not return after forwarding the signal")
	}
}

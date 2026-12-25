package resourcelock

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSharedCompatibleAndExclusiveBlocks(t *testing.T) {
	lockDir := filepath.Join(t.TempDir(), "locks")
	spec := PathSpec(filepath.Join(t.TempDir(), "resource.db"), Shared)
	firstShared, err := Acquire(context.Background(), lockDir, time.Second, spec)
	if err != nil {
		t.Fatal(err)
	}
	defer firstShared.Release()
	secondShared, err := Acquire(context.Background(), lockDir, 100*time.Millisecond, spec)
	if err != nil {
		t.Fatalf("second shared lock: %v", err)
	}
	exclusiveSpec := spec
	exclusiveSpec.Mode = Exclusive
	if _, err := Acquire(context.Background(), lockDir, 100*time.Millisecond, exclusiveSpec); err == nil {
		t.Fatal("exclusive lock must not succeed while shared locks are held")
	}
	secondShared.Release()
	firstShared.Release()
	exclusive, err := Acquire(context.Background(), lockDir, time.Second, exclusiveSpec)
	if err != nil {
		t.Fatalf("exclusive lock after release: %v", err)
	}
	exclusive.Release()
}

func TestAliasPathsShareLockKey(t *testing.T) {
	base := t.TempDir()
	realDir := filepath.Join(base, "real")
	if err := os.MkdirAll(realDir, 0o700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(base, "alias")
	if err := os.Symlink(realDir, alias); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	lockDir := filepath.Join(base, "locks")
	realPath := filepath.Join(realDir, "memory.db")
	aliasPath := filepath.Join(alias, "memory.db")
	first, err := Acquire(context.Background(), lockDir, time.Second, PathSpec(realPath, Exclusive))
	if err != nil {
		t.Fatal(err)
	}
	defer first.Release()
	if _, err := Acquire(
		context.Background(),
		lockDir,
		100*time.Millisecond,
		PathSpec(aliasPath, Exclusive),
	); err == nil {
		t.Fatal("symlinked alias must resolve to the same lock")
	}
}

func TestResourceLockHelperProcess(t *testing.T) {
	if os.Getenv("RESOURCELOCK_HELPER") != "1" {
		return
	}
	lockDir := os.Getenv("RESOURCELOCK_LOCKDIR")
	target := os.Getenv("RESOURCELOCK_TARGET")
	handle, err := Acquire(context.Background(), lockDir, time.Second, PathSpec(target, Exclusive))
	if err != nil {
		os.Exit(2)
	}
	defer handle.Release()
	_, _ = os.Stdout.WriteString("READY\n")
	buf := make([]byte, 1)
	_, _ = os.Stdin.Read(buf)
	time.Sleep(30 * time.Second)
}

func TestProcessExitReleasesLock(t *testing.T) {
	base := t.TempDir()
	lockDir := filepath.Join(base, "locks")
	target := filepath.Join(base, "memory.db")
	cmd := exec.Command(os.Args[0], "-test.run=^TestResourceLockHelperProcess$")
	cmd.Env = append(os.Environ(),
		"RESOURCELOCK_HELPER=1",
		"RESOURCELOCK_LOCKDIR="+lockDir,
		"RESOURCELOCK_TARGET="+target,
	)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ready := make(chan error, 1)
	go func() {
		line, err := bufio.NewReader(stdout).ReadString('\n')
		if err == nil && !strings.Contains(line, "READY") {
			err = os.ErrInvalid
		}
		ready <- err
	}()
	select {
	case err := <-ready:
		if err != nil {
			_ = cmd.Process.Kill()
			t.Fatalf("helper did not acquire lock: %v", err)
		}
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("helper timed out")
	}
	if _, err := Acquire(context.Background(), lockDir, 100*time.Millisecond, PathSpec(target, Exclusive)); err == nil {
		t.Fatal("lock must be held while helper process is alive")
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	_ = stdin.Close()
	recovered, err := Acquire(context.Background(), lockDir, time.Second, PathSpec(target, Exclusive))
	if err != nil {
		t.Fatalf("lock must be released after process exit: %v", err)
	}
	recovered.Release()
}

func TestHandleReleaseErrIdempotent(t *testing.T) {
	var nilHandle *Handle
	if err := nilHandle.ReleaseErr(); err != nil {
		t.Fatalf("nil handle ReleaseErr returned error: %v", err)
	}

	base := t.TempDir()
	lockDir := filepath.Join(base, "locks")
	spec := PathSpec(filepath.Join(base, "resource.db"), Exclusive)
	handle, err := Acquire(context.Background(), lockDir, time.Second, spec)
	if err != nil {
		t.Fatal(err)
	}

	errs := make(chan error, 8)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- handle.ReleaseErr()
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent ReleaseErr returned error: %v", err)
		}
	}
	if err := handle.ReleaseErr(); err != nil {
		t.Fatalf("repeated ReleaseErr returned error: %v", err)
	}

	reacquired, err := Acquire(context.Background(), lockDir, 200*time.Millisecond, spec)
	if err != nil {
		t.Fatalf("lock should be available after ReleaseErr: %v", err)
	}
	if err := reacquired.ReleaseErr(); err != nil {
		t.Fatalf("reacquired ReleaseErr failed: %v", err)
	}
}

func TestHandleReleaseErrReportsFailureAndReleasesRemaining(t *testing.T) {
	base := t.TempDir()
	lockDir := filepath.Join(base, "locks")
	specA := PathSpec(filepath.Join(base, "a.db"), Exclusive)
	specB := PathSpec(filepath.Join(base, "b.db"), Exclusive)

	handle, err := Acquire(context.Background(), lockDir, time.Second, specA, specB)
	if err != nil {
		t.Fatal(err)
	}
	if len(handle.files) != 2 {
		t.Fatalf("expected 2 lock files, got %d", len(handle.files))
	}

	// Pre-close the last acquired file so reverse-order release hits an error
	// first and must still continue unlocking and closing the earlier file.
	if err := handle.files[1].Close(); err != nil {
		t.Fatal(err)
	}
	if err := handle.ReleaseErr(); err == nil {
		t.Fatal("expected ReleaseErr to return error for pre-closed lock file")
	}
	if err := handle.ReleaseErr(); err != nil {
		t.Fatalf("second ReleaseErr should be idempotent, got: %v", err)
	}

	reacquiredA, err := Acquire(context.Background(), lockDir, 200*time.Millisecond, specA)
	if err != nil {
		t.Fatalf("specA must be released despite error on another file: %v", err)
	}
	reacquiredA.Release()

	reacquiredB, err := Acquire(context.Background(), lockDir, 200*time.Millisecond, specB)
	if err != nil {
		t.Fatalf("specB must be released after close: %v", err)
	}
	reacquiredB.Release()
}

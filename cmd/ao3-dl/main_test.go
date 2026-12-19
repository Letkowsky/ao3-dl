package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func fixturePath(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs("../../internal/ao3/testdata/oneshot.html")
	if err != nil {
		t.Fatalf("resolve fixture path: %v", err)
	}
	return p
}

func waitForSubstring(t *testing.T, buf *syncBuffer, want string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if strings.Contains(buf.String(), want) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %q in output:\n%s", want, buf.String())
}

func TestRunMainPrintsAbsoluteSaveLocation(t *testing.T) {
	fixture := fixturePath(t)
	tmpDir := t.TempDir()
	t.Chdir(tmpDir)

	var stdout, stderr bytes.Buffer
	code := runMain(
		[]string{"--from-html", fixture, "-f", "epub", "-c", "all", "--no-images"},
		strings.NewReader(""),
		&stdout,
		&stderr,
		"linux",
		false,
	)
	if code != 0 {
		t.Fatalf("runMain exited %d, stderr:\n%s", code, stderr.String())
	}

	entries, err := os.ReadDir(tmpDir)
	if err != nil {
		t.Fatalf("read temp dir: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 output file in %s, got %d", tmpDir, len(entries))
	}

	expectedPath := filepath.Join(tmpDir, entries[0].Name())
	wantLine := "Output saved to: " + expectedPath
	if !strings.Contains(stdout.String(), wantLine) {
		t.Fatalf("stdout missing %q:\n%s", wantLine, stdout.String())
	}
	if strings.Contains(stdout.String(), "Press Enter to exit...") {
		t.Fatalf("unexpected pause prompt on linux:\n%s", stdout.String())
	}
}

func TestRunMainWindowsInteractivePausesUntilEnter(t *testing.T) {
	fixture := fixturePath(t)
	tmpDir := t.TempDir()
	outPath := filepath.Join(tmpDir, "book.epub")

	stdinR, stdinW := io.Pipe()
	defer stdinR.Close()
	defer stdinW.Close()

	var stdout, stderr syncBuffer
	done := make(chan int, 1)

	go func() {
		done <- runMain(
			[]string{"--from-html", fixture, "-f", "epub", "-c", "all", "--no-images", "-o", outPath},
			stdinR,
			&stdout,
			&stderr,
			"windows",
			true,
		)
	}()

	waitForSubstring(t, &stdout, "Output saved to: "+outPath, 5*time.Second)
	waitForSubstring(t, &stdout, "Press Enter to exit...", 5*time.Second)

	select {
	case code := <-done:
		t.Fatalf("expected runMain to stay open until Enter is pressed, but exited early with %d", code)
	default:
	}

	if _, err := stdinW.Write([]byte("\r\n")); err != nil {
		t.Fatalf("write enter to stdin: %v", err)
	}
	_ = stdinW.Close()

	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("runMain exited %d, stderr:\n%s", code, stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for runMain to exit after Enter")
	}
}

func TestRunMainWindowsInteractivePausesOnError(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runMain(
		[]string{"not-a-valid-ao3-url"},
		strings.NewReader("\r\n"),
		&stdout,
		&stderr,
		"windows",
		true,
	)
	if code != 1 {
		t.Fatalf("expected exit code 1, got %d", code)
	}
	if !strings.Contains(stderr.String(), "Error:") {
		t.Fatalf("expected error message on stderr, got:\n%s", stderr.String())
	}
	if !strings.Contains(stdout.String(), "Press Enter to exit...") {
		t.Fatalf("expected pause prompt on stdout, got:\n%s", stdout.String())
	}
}

func TestRunMainSkipsPauseWhenExpected(t *testing.T) {
	fixture := fixturePath(t)
	tmpDir := t.TempDir()

	cases := []struct {
		name           string
		args           []string
		goos           string
		interactiveTTY bool
		wantCode       int
	}{
		{
			name:           "linux interactive",
			args:           []string{"--from-html", fixture, "-f", "epub", "-c", "all", "--no-images", "-o", filepath.Join(tmpDir, "linux.epub")},
			goos:           "linux",
			interactiveTTY: true,
			wantCode:       0,
		},
		{
			name:           "windows non-tty",
			args:           []string{"--from-html", fixture, "-f", "epub", "-c", "all", "--no-images", "-o", filepath.Join(tmpDir, "win-pipe.epub")},
			goos:           "windows",
			interactiveTTY: false,
			wantCode:       0,
		},
		{
			name:           "windows no-pause normal run",
			args:           []string{"--no-pause", "--from-html", fixture, "-f", "epub", "-c", "all", "--no-images", "-o", filepath.Join(tmpDir, "win-nopause.epub")},
			goos:           "windows",
			interactiveTTY: true,
			wantCode:       0,
		},
		{
			name:           "windows no-pause on invalid flag",
			args:           []string{"--no-pause", "--does-not-exist"},
			goos:           "windows",
			interactiveTTY: true,
			wantCode:       1,
		},
		{
			name:           "windows no-pause on invalid url",
			args:           []string{"--no-pause", "not-a-valid-ao3-url"},
			goos:           "windows",
			interactiveTTY: true,
			wantCode:       1,
		},
		{
			name:           "windows version",
			args:           []string{"--version"},
			goos:           "windows",
			interactiveTTY: true,
			wantCode:       0,
		},
		{
			name:           "windows help",
			args:           []string{"--help"},
			goos:           "windows",
			interactiveTTY: true,
			wantCode:       0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := runMain(tc.args, strings.NewReader(""), &stdout, &stderr, tc.goos, tc.interactiveTTY)
			if code != tc.wantCode {
				t.Fatalf("got exit code %d, want %d (stderr: %s)", code, tc.wantCode, stderr.String())
			}
			if strings.Contains(stdout.String(), "Press Enter to exit...") {
				t.Fatalf("unexpected pause prompt in stdout:\n%s", stdout.String())
			}
		})
	}
}

func TestIsAbortError(t *testing.T) {
	if !isAbortError(context.Canceled) {
		t.Fatal("expected context.Canceled to be treated as abort error")
	}
	if !isAbortError(fmt.Errorf("wrapped: %w", context.Canceled)) {
		t.Fatal("expected wrapped context.Canceled to be treated as abort error")
	}
	if isAbortError(fmt.Errorf("network failure")) {
		t.Fatal("expected unrelated error not to be treated as abort error")
	}
	if shouldPauseOnExit("windows", true, isAbortError(context.Canceled)) {
		t.Fatal("expected abort error to skip pause on exit")
	}
}

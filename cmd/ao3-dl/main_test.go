package main

import (
	"bytes"
	"context"
	"errors"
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

func writeVariantFixture(t *testing.T, rating, warning string) string {
	t.Helper()
	data, err := os.ReadFile(fixturePath(t))
	if err != nil {
		t.Fatalf("read base fixture: %v", err)
	}
	modified := strings.Replace(string(data), "General Audiences", rating, 1)
	modified = strings.Replace(modified, "No Archive Warnings Apply", warning, 1)
	p := filepath.Join(t.TempDir(), "variant.html")
	if err := os.WriteFile(p, []byte(modified), 0o600); err != nil {
		t.Fatalf("write variant fixture: %v", err)
	}
	return p
}

const maturePromptText = "This work could contain mature or sensitive content. Do you want to continue?"

func TestRunMainMatureWorkDefaultYesContinues(t *testing.T) {
	fixture := writeVariantFixture(t, "Mature", "No Archive Warnings Apply")
	outPath := filepath.Join(t.TempDir(), "mature.epub")

	var stdout, stderr bytes.Buffer
	code := runMain(
		[]string{"--from-html", fixture, "-f", "epub", "-c", "all", "--no-images", "-o", outPath},
		strings.NewReader("\n"),
		&stdout,
		&stderr,
		"linux",
		false,
	)
	if code != 0 {
		t.Fatalf("runMain exited %d, stderr:\n%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), maturePromptText) {
		t.Fatalf("expected mature content prompt in stdout:\n%s", stdout.String())
	}
	if _, err := os.Stat(outPath); err != nil {
		t.Fatalf("expected output file %s to exist: %v", outPath, err)
	}
}

func TestRunMainMatureWorkDeclinedCancelsDownload(t *testing.T) {
	fixture := writeVariantFixture(t, "Explicit", "No Archive Warnings Apply")
	outPath := filepath.Join(t.TempDir(), "explicit.epub")

	var stdout, stderr bytes.Buffer
	code := runMain(
		[]string{"--from-html", fixture, "-f", "epub", "-c", "all", "--no-images", "-o", outPath},
		strings.NewReader("n\n"),
		&stdout,
		&stderr,
		"linux",
		false,
	)
	if code != 0 {
		t.Fatalf("runMain exited %d, stderr:\n%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), maturePromptText) {
		t.Fatalf("expected mature content prompt in stdout:\n%s", stdout.String())
	}
	if !strings.Contains(stdout.String(), "Download cancelled.") {
		t.Fatalf("expected cancellation message in stdout:\n%s", stdout.String())
	}
	if strings.Contains(stdout.String(), "Generating ") || strings.Contains(stdout.String(), "Output saved to:") {
		t.Fatalf("did not expect generation or save output after decline:\n%s", stdout.String())
	}
	if _, err := os.Stat(outPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected output file %s not to exist, got err=%v", outPath, err)
	}
}

func TestRunMainSensitiveWarningOnTeenWorkPrompts(t *testing.T) {
	fixture := writeVariantFixture(t, "Teen And Up Audiences", "Graphic Depictions Of Violence")
	outPath := filepath.Join(t.TempDir(), "teen-violence.epub")

	var stdout, stderr bytes.Buffer
	code := runMain(
		[]string{"--from-html", fixture, "-f", "epub", "-c", "all", "--no-images", "-o", outPath},
		strings.NewReader("no\n"),
		&stdout,
		&stderr,
		"linux",
		false,
	)
	if code != 0 {
		t.Fatalf("runMain exited %d, stderr:\n%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), maturePromptText) {
		t.Fatalf("expected mature content prompt in stdout:\n%s", stdout.String())
	}
	if !strings.Contains(stdout.String(), "Download cancelled.") {
		t.Fatalf("expected cancellation message in stdout:\n%s", stdout.String())
	}
	if _, err := os.Stat(outPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected output file %s not to exist, got err=%v", outPath, err)
	}
}

func TestRunMainNotRatedWorkPrompts(t *testing.T) {
	fixture := writeVariantFixture(t, "Not Rated", "No Archive Warnings Apply")
	outPath := filepath.Join(t.TempDir(), "not-rated.epub")

	var stdout, stderr bytes.Buffer
	code := runMain(
		[]string{"--from-html", fixture, "-f", "epub", "-c", "all", "--no-images", "-o", outPath},
		strings.NewReader("y\n"),
		&stdout,
		&stderr,
		"linux",
		false,
	)
	if code != 0 {
		t.Fatalf("runMain exited %d, stderr:\n%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), maturePromptText) {
		t.Fatalf("expected mature content prompt in stdout:\n%s", stdout.String())
	}
	if _, err := os.Stat(outPath); err != nil {
		t.Fatalf("expected output file %s to exist: %v", outPath, err)
	}
}

func TestRunMainYesFlagSkipsMaturePrompt(t *testing.T) {
	fixture := writeVariantFixture(t, "Mature", "Major Character Death")
	outPath := filepath.Join(t.TempDir(), "mature-yes.epub")

	var stdout, stderr bytes.Buffer
	code := runMain(
		[]string{"-y", "--from-html", fixture, "-f", "epub", "-c", "all", "--no-images", "-o", outPath},
		strings.NewReader(""),
		&stdout,
		&stderr,
		"linux",
		false,
	)
	if code != 0 {
		t.Fatalf("runMain exited %d, stderr:\n%s", code, stderr.String())
	}
	if strings.Contains(stdout.String(), maturePromptText) {
		t.Fatalf("did not expect mature content prompt with -y flag:\n%s", stdout.String())
	}
	if _, err := os.Stat(outPath); err != nil {
		t.Fatalf("expected output file %s to exist: %v", outPath, err)
	}
}

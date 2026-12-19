//go:build !windows

package prompt

import "io"

func flushConsoleInput(_ io.Reader) {}

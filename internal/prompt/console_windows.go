//go:build windows

package prompt

import (
	"io"
	"os"

	"golang.org/x/sys/windows"
)

func flushConsoleInput(in io.Reader) {
	f, ok := in.(*os.File)
	if !ok {
		return
	}
	_ = windows.FlushConsoleInputBuffer(windows.Handle(f.Fd()))
}

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/letkowsky/ao3-dl/internal/ao3"
	"github.com/letkowsky/ao3-dl/internal/ebook"
	"github.com/letkowsky/ao3-dl/internal/model"
	"github.com/letkowsky/ao3-dl/internal/prompt"
)

var version = "0.3.1"

func main() {
	code := runMain(
		os.Args[1:],
		os.Stdin,
		os.Stdout,
		os.Stderr,
		runtime.GOOS,
		prompt.IsInteractiveTerminal(os.Stdin, os.Stdout),
	)
	if code != 0 {
		os.Exit(code)
	}
}

func runMain(args []string, stdin io.Reader, stdout, stderr io.Writer, goos string, interactiveTTY bool) int {
	prompter := prompt.New(stdin, stdout)
	skipPause, err := run(args, prompter, stdout, stderr)
	if hasNoPauseArg(args) {
		skipPause = true
	}
	exitCode := 0
	if err != nil {
		fmt.Fprintf(stderr, "Error: %v\n", err)
		exitCode = 1
		if isAbortError(err) {
			skipPause = true
		}
	}
	if shouldPauseOnExit(goos, interactiveTTY, skipPause) {
		prompter.WaitForExit()
	}
	return exitCode
}

func shouldPauseOnExit(goos string, interactiveTTY bool, skipPause bool) bool {
	return goos == "windows" && interactiveTTY && !skipPause
}

func isAbortError(err error) bool {
	return prompt.IsUserAbort(err) || errors.Is(err, context.Canceled)
}

func hasNoPauseArg(args []string) bool {
	for _, a := range args {
		if a == "--" {
			break
		}
		if a == "--no-pause" || a == "-no-pause" || strings.HasPrefix(a, "--no-pause=") || strings.HasPrefix(a, "-no-pause=") {
			return true
		}
	}
	return false
}

func run(args []string, prompter *prompt.Prompter, stdout, stderr io.Writer) (bool, error) {
	var (
		formatFlag   string
		chaptersFlag string
		outputFlag   string
		cookieFlag   string
		fromHTMLFlag string
		delayFlag    time.Duration
		imagesFlag   bool
		noImagesFlag bool
		noSkinFlag   bool
		noPauseFlag  bool
		yesFlag      bool
		showVersion  bool
	)

	fs := flag.NewFlagSet("ao3-dl", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&formatFlag, "format", "", "Output format: epub, azw3, mobi, or html")
	fs.StringVar(&formatFlag, "f", "", "Output format (shorthand)")
	fs.StringVar(&chaptersFlag, "chapters", "", "Chapters to download: all or range (e.g. 1-5, 8)")
	fs.StringVar(&chaptersFlag, "c", "", "Chapters to download (shorthand)")
	fs.StringVar(&outputFlag, "output", "", "Output file path (optional)")
	fs.StringVar(&outputFlag, "o", "", "Output file path (shorthand)")
	fs.StringVar(&cookieFlag, "cookie", "", "Cookie header for restricted works (e.g. _otwarchive_session=...)")
	fs.StringVar(&fromHTMLFlag, "from-html", "", "Convert a locally saved AO3 HTML file instead of fetching online")
	fs.DurationVar(&delayFlag, "delay", ao3.DefaultDelay, "Delay between individual chapter requests")
	fs.BoolVar(&imagesFlag, "images", false, "Include inline images without prompting")
	fs.BoolVar(&noImagesFlag, "no-images", false, "Exclude inline images without prompting")
	fs.BoolVar(&noSkinFlag, "no-workskin", false, "Do not embed the author's custom AO3 Work Skin CSS")
	fs.BoolVar(&noPauseFlag, "no-pause", false, "Exit immediately without waiting for Enter on Windows")
	fs.BoolVar(&yesFlag, "yes", false, "Automatically confirm mature or sensitive content prompt")
	fs.BoolVar(&yesFlag, "y", false, "Automatically confirm mature or sensitive content prompt (shorthand)")
	fs.BoolVar(&showVersion, "version", false, "Print version and exit")

	fs.Usage = func() {
		fmt.Fprintf(stderr, "ao3-dl %s - Download Archive of Our Own works to EPUB, AZW3, MOBI, or HTML\n\n", version)
		fmt.Fprintf(stderr, "Usage:\n  ao3-dl [flags] [url-or-work-id]\n\n")
		fmt.Fprintf(stderr, "Defaults (used in interactive prompts or when flags are omitted):\n")
		fmt.Fprintf(stderr, "  Format:        epub (choices: epub [default], azw3, mobi, html)\n")
		fmt.Fprintf(stderr, "  Chapters:      all  (entire work [default], range like 1-5, or checklist)\n")
		fmt.Fprintf(stderr, "  Images:        included by default (use --no-images to skip)\n")
		fmt.Fprintf(stderr, "  Work Skin:     included by default (use --no-workskin to skip)\n")
		fmt.Fprintf(stderr, "  Output Path:   <Title> - <Author>[ (Ch X-Y)].<ext>\n")
		fmt.Fprintf(stderr, "  Request Delay: %s between individual chapter requests\n\n", ao3.DefaultDelay)
		fmt.Fprintf(stderr, "Examples:\n")
		fmt.Fprintf(stderr, "  ao3-dl https://archiveofourown.org/works/12345678?view_full_work=true\n")
		fmt.Fprintf(stderr, "  ao3-dl -f epub -c 1-5 --no-images 12345678\n")
		fmt.Fprintf(stderr, "  ao3-dl --from-html saved_work.html -f azw3\n\n")
		fmt.Fprintf(stderr, "Flags:\n")
		fmt.Fprintf(stderr, "  -f, --format <fmt>       Output format: epub (default), azw3, mobi, html\n")
		fmt.Fprintf(stderr, "  -c, --chapters <expr>    Chapters to download: all (default) or range (e.g. 1-5, 8)\n")
		fmt.Fprintf(stderr, "  -o, --output <path>      Output file path (default: \"<Title> - <Author>.<ext>\")\n")
		fmt.Fprintf(stderr, "      --images             Include inline images without prompting (default behavior)\n")
		fmt.Fprintf(stderr, "      --no-images          Exclude inline images without prompting\n")
		fmt.Fprintf(stderr, "      --no-workskin        Omit the author's custom AO3 Work Skin CSS (included by default)\n")
		fmt.Fprintf(stderr, "      --cookie <string>    Session cookie header for login-restricted works\n")
		fmt.Fprintf(stderr, "      --from-html <file>   Convert a locally saved AO3 HTML file offline\n")
		fmt.Fprintf(stderr, "      --delay <duration>   Delay between individual chapter requests (default: %s)\n", ao3.DefaultDelay)
		fmt.Fprintf(stderr, "      --no-pause           Exit immediately without waiting for Enter on Windows\n")
		fmt.Fprintf(stderr, "  -y, --yes                Automatically confirm mature or sensitive content prompt\n")
		fmt.Fprintf(stderr, "      --version            Print version and exit\n")
		fmt.Fprintf(stderr, "  -h, --help               Show this help message and exit\n")
	}

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return true, nil
		}
		return noPauseFlag, err
	}

	if showVersion {
		fmt.Fprintf(stdout, "ao3-dl %s\n", version)
		return true, nil
	}

	if imagesFlag && noImagesFlag {
		return noPauseFlag, fmt.Errorf("--images and --no-images cannot be used together")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	logFn := func(msg string) {
		fmt.Fprintln(stderr, msg)
	}

	client, err := ao3.NewClient(ao3.ClientOptions{
		Delay:  delayFlag,
		Cookie: cookieFlag,
	})
	if err != nil {
		return noPauseFlag, err
	}

	var (
		work   *model.Work
		cached map[int]model.Chapter
	)

	if strings.TrimSpace(fromHTMLFlag) != "" {
		fmt.Fprintf(stdout, "Reading local HTML file: %s\n", fromHTMLFlag)
		work, cached, err = ao3.LoadFromHTMLFile(fromHTMLFlag)
		if err != nil {
			return noPauseFlag, err
		}
	} else {
		rawURL := ""
		if fs.NArg() > 0 {
			rawURL = fs.Arg(0)
		} else {
			rawURL, err = prompter.AskWorkURL()
			if err != nil {
				return noPauseFlag, err
			}
		}

		workID, _, err := ao3.ParseWorkURL(rawURL)
		if err != nil {
			return noPauseFlag, err
		}

		fmt.Fprintf(stdout, "Fetching work metadata for ID %s...\n", workID)
		work, cached, err = client.FetchInitialWork(ctx, workID, logFn)
		if err != nil {
			return noPauseFlag, err
		}
	}

	prompter.PrintWorkSummary(work)

	if reasons := work.MatureOrSensitiveReasons(); len(reasons) > 0 && !yesFlag {
		proceed, err := prompter.AskMatureContent(reasons)
		if err != nil {
			return noPauseFlag, err
		}
		if !proceed {
			fmt.Fprintln(stdout, "Download cancelled.")
			return noPauseFlag, nil
		}
	}

	// 1. Format selection.
	var format model.Format
	if strings.TrimSpace(formatFlag) != "" {
		format, err = model.ParseFormat(formatFlag)
		if err != nil {
			return noPauseFlag, err
		}
	} else {
		format, err = prompter.AskFormat()
		if err != nil {
			return noPauseFlag, err
		}
	}

	// 2. Chapter / parts selection.
	var (
		selectedNums []int
		allChapters  bool
	)
	if strings.TrimSpace(chaptersFlag) != "" {
		selectedNums, err = model.ParseChapterSelection(chaptersFlag, work.TotalChapters())
		if err != nil {
			return noPauseFlag, err
		}
		allChapters = len(selectedNums) == work.TotalChapters()
	} else {
		selectedNums, allChapters, err = prompter.AskChapters(work)
		if err != nil {
			return noPauseFlag, err
		}
	}

	// 3. Inline images selection.
	var includeImages bool
	switch {
	case imagesFlag:
		includeImages = true
	case noImagesFlag:
		includeImages = false
	default:
		includeImages, err = prompter.AskIncludeImages()
		if err != nil {
			return noPauseFlag, err
		}
	}

	if strings.TrimSpace(fromHTMLFlag) != "" {
		if err := client.FinalizeLocalWork(ctx, work, cached, fromHTMLFlag, selectedNums, includeImages, logFn); err != nil {
			return noPauseFlag, err
		}
	} else {
		if err := client.LoadSelectedChapters(ctx, work, cached, selectedNums, includeImages, logFn); err != nil {
			return noPauseFlag, err
		}
	}

	opts := model.ExportOptions{
		Format:           format,
		SelectedChapters: selectedNums,
		AllChapters:      allChapters,
		IncludeImages:    includeImages,
		IncludeWorkSkin:  !noSkinFlag,
		OutputPath:       outputFlag,
	}

	outPath := strings.TrimSpace(outputFlag)
	if outPath == "" {
		outPath = model.DefaultOutputFilename(work, opts)
	}

	fmt.Fprintf(stdout, "Generating %s: %s\n", strings.ToUpper(string(format)), outPath)
	if err := ebook.Write(work, opts, outPath); err != nil {
		return noPauseFlag, err
	}

	savedPath := outPath
	if absPath, absErr := filepath.Abs(outPath); absErr == nil {
		savedPath = absPath
	}

	info, err := os.Stat(outPath)
	if err == nil {
		fmt.Fprintf(stdout, "Done! Saved %s (%d chapters, %d embedded images, %.1f KiB)\n",
			outPath, len(work.Chapters), len(work.Images), float64(info.Size())/1024.0)
	} else {
		fmt.Fprintf(stdout, "Done! Saved %s\n", outPath)
	}
	fmt.Fprintf(stdout, "Output saved to: %s\n", savedPath)
	return noPauseFlag, nil
}

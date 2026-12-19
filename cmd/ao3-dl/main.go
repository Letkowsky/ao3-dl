package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/letkowsky/ao3-dl/internal/ao3"
	"github.com/letkowsky/ao3-dl/internal/ebook"
	"github.com/letkowsky/ao3-dl/internal/model"
	"github.com/letkowsky/ao3-dl/internal/prompt"
)

var version = "0.1.0-dev"

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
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
		showVersion  bool
	)

	fs := flag.NewFlagSet("ao3-dl", flag.ContinueOnError)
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
	fs.BoolVar(&showVersion, "version", false, "Print version and exit")

	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "ao3-dl %s - Download Archive of Our Own works to EPUB, AZW3, MOBI, or HTML\n\n", version)
		fmt.Fprintf(os.Stderr, "Usage:\n  ao3-dl [flags] [url-or-work-id]\n\n")
		fmt.Fprintf(os.Stderr, "Defaults (used in interactive prompts or when flags are omitted):\n")
		fmt.Fprintf(os.Stderr, "  Format:        epub (choices: epub [default], azw3, mobi, html)\n")
		fmt.Fprintf(os.Stderr, "  Chapters:      all  (entire work [default], range like 1-5, or checklist)\n")
		fmt.Fprintf(os.Stderr, "  Images:        included by default (use --no-images to skip)\n")
		fmt.Fprintf(os.Stderr, "  Work Skin:     included by default (use --no-workskin to skip)\n")
		fmt.Fprintf(os.Stderr, "  Output Path:   <Title> - <Author>[ (Ch X-Y)].<ext>\n")
		fmt.Fprintf(os.Stderr, "  Request Delay: %s between individual chapter requests\n\n", ao3.DefaultDelay)
		fmt.Fprintf(os.Stderr, "Examples:\n")
		fmt.Fprintf(os.Stderr, "  ao3-dl https://archiveofourown.org/works/12345678?view_full_work=true\n")
		fmt.Fprintf(os.Stderr, "  ao3-dl -f epub -c 1-5 --no-images 12345678\n")
		fmt.Fprintf(os.Stderr, "  ao3-dl --from-html saved_work.html -f azw3\n\n")
		fmt.Fprintf(os.Stderr, "Flags:\n")
		fmt.Fprintf(os.Stderr, "  -f, --format <fmt>       Output format: epub (default), azw3, mobi, html\n")
		fmt.Fprintf(os.Stderr, "  -c, --chapters <expr>    Chapters to download: all (default) or range (e.g. 1-5, 8)\n")
		fmt.Fprintf(os.Stderr, "  -o, --output <path>      Output file path (default: \"<Title> - <Author>.<ext>\")\n")
		fmt.Fprintf(os.Stderr, "      --images             Include inline images without prompting (default behavior)\n")
		fmt.Fprintf(os.Stderr, "      --no-images          Exclude inline images without prompting\n")
		fmt.Fprintf(os.Stderr, "      --no-workskin        Omit the author's custom AO3 Work Skin CSS (included by default)\n")
		fmt.Fprintf(os.Stderr, "      --cookie <string>    Session cookie header for login-restricted works\n")
		fmt.Fprintf(os.Stderr, "      --from-html <file>   Convert a locally saved AO3 HTML file offline\n")
		fmt.Fprintf(os.Stderr, "      --delay <duration>   Delay between individual chapter requests (default: %s)\n", ao3.DefaultDelay)
		fmt.Fprintf(os.Stderr, "      --version            Print version and exit\n")
		fmt.Fprintf(os.Stderr, "  -h, --help               Show this help message and exit\n")
	}

	if err := fs.Parse(os.Args[1:]); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}

	if showVersion {
		fmt.Printf("ao3-dl %s\n", version)
		return nil
	}

	if imagesFlag && noImagesFlag {
		return fmt.Errorf("--images and --no-images cannot be used together")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	prompter := prompt.New(os.Stdin, os.Stdout)
	logFn := func(msg string) {
		fmt.Fprintln(os.Stderr, msg)
	}

	client, err := ao3.NewClient(ao3.ClientOptions{
		Delay:  delayFlag,
		Cookie: cookieFlag,
	})
	if err != nil {
		return err
	}

	var (
		work   *model.Work
		cached map[int]model.Chapter
	)

	if strings.TrimSpace(fromHTMLFlag) != "" {
		fmt.Fprintf(os.Stdout, "Reading local HTML file: %s\n", fromHTMLFlag)
		work, cached, err = ao3.LoadFromHTMLFile(fromHTMLFlag)
		if err != nil {
			return err
		}
	} else {
		rawURL := ""
		if fs.NArg() > 0 {
			rawURL = fs.Arg(0)
		} else {
			rawURL, err = prompter.AskWorkURL()
			if err != nil {
				return err
			}
		}

		workID, _, err := ao3.ParseWorkURL(rawURL)
		if err != nil {
			return err
		}

		fmt.Fprintf(os.Stdout, "Fetching work metadata for ID %s...\n", workID)
		work, cached, err = client.FetchInitialWork(ctx, workID, logFn)
		if err != nil {
			return err
		}
	}

	prompter.PrintWorkSummary(work)

	// 1. Format selection.
	var format model.Format
	if strings.TrimSpace(formatFlag) != "" {
		format, err = model.ParseFormat(formatFlag)
		if err != nil {
			return err
		}
	} else {
		format, err = prompter.AskFormat()
		if err != nil {
			return err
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
			return err
		}
		allChapters = len(selectedNums) == work.TotalChapters()
	} else {
		selectedNums, allChapters, err = prompter.AskChapters(work)
		if err != nil {
			return err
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
			return err
		}
	}

	if strings.TrimSpace(fromHTMLFlag) != "" {
		if err := client.FinalizeLocalWork(ctx, work, cached, fromHTMLFlag, selectedNums, includeImages, logFn); err != nil {
			return err
		}
	} else {
		if err := client.LoadSelectedChapters(ctx, work, cached, selectedNums, includeImages, logFn); err != nil {
			return err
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

	fmt.Fprintf(os.Stdout, "Generating %s: %s\n", strings.ToUpper(string(format)), outPath)
	if err := ebook.Write(work, opts, outPath); err != nil {
		return err
	}

	info, err := os.Stat(outPath)
	if err == nil {
		fmt.Fprintf(os.Stdout, "Done! Saved %s (%d chapters, %d embedded images, %.1f KiB)\n",
			outPath, len(work.Chapters), len(work.Images), float64(info.Size())/1024.0)
	} else {
		fmt.Fprintf(os.Stdout, "Done! Saved %s\n", outPath)
	}
	return nil
}

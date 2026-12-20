package prompt

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/mattn/go-isatty"

	"github.com/letkowsky/ao3-dl/internal/ao3"
	"github.com/letkowsky/ao3-dl/internal/model"
)

// Prompter handles interactive CLI prompts with a rich TUI on TTY terminals
// and a clean line-based fallback for piped/non-TTY environments.
type Prompter struct {
	In     io.Reader
	Out    io.Writer
	UseTUI bool
	scan   *bufio.Scanner
}

// IsInteractiveTerminal reports whether both in and out are interactive
// terminal/console file descriptors.
func IsInteractiveTerminal(in io.Reader, out io.Writer) bool {
	fIn, okIn := in.(*os.File)
	fOut, okOut := out.(*os.File)
	if !okIn || !okOut {
		return false
	}
	return isatty.IsTerminal(fIn.Fd()) && isatty.IsTerminal(fOut.Fd())
}

// New constructs a Prompter, automatically selecting TUI mode when both stdin
// and stdout are interactive terminals (unless AO3DL_SIMPLE_PROMPT=1).
func New(in io.Reader, out io.Writer) *Prompter {
	useTUI := os.Getenv("AO3DL_SIMPLE_PROMPT") != "1" && IsInteractiveTerminal(in, out)
	return &Prompter{
		In:     in,
		Out:    out,
		UseTUI: useTUI,
	}
}

// IsUserAbort reports whether err was caused by the user aborting an
// interactive prompt (e.g. pressing Ctrl+C).
func IsUserAbort(err error) bool {
	return errors.Is(err, huh.ErrUserAborted)
}

// WaitForExit prompts the user to press Enter before closing the console.
func (p *Prompter) WaitForExit() {
	flushConsoleInput(p.In)
	fmt.Fprint(p.Out, "\nPress Enter to exit...")
	if p.scan != nil {
		p.scan.Scan()
		return
	}
	_, _ = bufio.NewReader(p.In).ReadBytes('\n')
}

func (p *Prompter) scanner() *bufio.Scanner {
	if p.scan == nil {
		p.scan = bufio.NewScanner(p.In)
	}
	return p.scan
}

func (p *Prompter) readLine() (string, error) {
	sc := p.scanner()
	if !sc.Scan() {
		if err := sc.Err(); err != nil {
			return "", err
		}
		return "", io.EOF
	}
	return strings.TrimSpace(sc.Text()), nil
}

// PrintWorkSummary displays a concise metadata card for the loaded AO3 work.
func (p *Prompter) PrintWorkSummary(w *model.Work) {
	authors := "Anonymous"
	if len(w.Authors) > 0 {
		authors = strings.Join(w.Authors, ", ")
	}
	fmt.Fprintln(p.Out)
	fmt.Fprintf(p.Out, "  Title:    %s\n", w.Title)
	fmt.Fprintf(p.Out, "  Author:   %s\n", authors)
	if len(w.Fandoms) > 0 {
		fmt.Fprintf(p.Out, "  Fandom:   %s\n", strings.Join(w.Fandoms, ", "))
	}
	if len(w.Rating) > 0 {
		fmt.Fprintf(p.Out, "  Rating:   %s\n", strings.Join(w.Rating, ", "))
	}
	if len(w.Warnings) > 0 {
		fmt.Fprintf(p.Out, "  Warnings: %s\n", strings.Join(w.Warnings, ", "))
	}
	if w.Words != "" {
		fmt.Fprintf(p.Out, "  Words:    %s\n", w.Words)
	}
	fmt.Fprintf(p.Out, "  Chapters: %d\n", w.TotalChapters())
	fmt.Fprintln(p.Out)
}

// MatureContentPrompt is the confirmation message displayed before downloading
// a work labeled with mature or sensitive content.
const MatureContentPrompt = "This work could contain mature or sensitive content. Do you want to continue?"

// AskMatureContent asks the user for permission before continuing to download
// a work labeled with mature or sensitive content. Defaults to yes (true).
func (p *Prompter) AskMatureContent(reasons []string) (bool, error) {
	if p.UseTUI {
		proceed := true
		confirm := huh.NewConfirm().
			Title(MatureContentPrompt).
			Affirmative("Yes (default)").
			Negative("No").
			Value(&proceed)
		if len(reasons) > 0 {
			confirm = confirm.Description(strings.Join(reasons, " • "))
		}
		if err := confirm.Run(); err != nil {
			return false, err
		}
		return proceed, nil
	}

	for {
		fmt.Fprintf(p.Out, "%s [Y/n] (default: yes): ", MatureContentPrompt)
		line, err := p.readLine()
		if err != nil {
			return false, err
		}
		switch strings.ToLower(line) {
		case "", "y", "yes":
			return true, nil
		case "n", "no":
			return false, nil
		default:
			fmt.Fprintln(p.Out, "Please answer y or n.")
		}
	}
}

// AskWorkURL prompts the user for an Archive of Our Own work link or numeric ID.
func (p *Prompter) AskWorkURL() (string, error) {
	if p.UseTUI {
		var raw string
		err := huh.NewInput().
			Title("Archive of Our Own work URL or ID").
			Placeholder("https://archiveofourown.org/works/12345678?view_full_work=true").
			Value(&raw).
			Validate(func(s string) error {
				_, _, err := ao3.ParseWorkURL(s)
				return err
			}).
			Run()
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(raw), nil
	}

	for {
		fmt.Fprint(p.Out, "Enter AO3 work URL or ID: ")
		line, err := p.readLine()
		if err != nil {
			return "", err
		}
		if _, _, err := ao3.ParseWorkURL(line); err != nil {
			fmt.Fprintf(p.Out, "Invalid input: %v\n", err)
			continue
		}
		return line, nil
	}
}

// AskFormat asks the user to choose one of the four output formats.
func (p *Prompter) AskFormat() (model.Format, error) {
	if p.UseTUI {
		selected := string(model.FormatEPUB)
		err := huh.NewSelect[string]().
			Title("Choose output format").
			Options(
				huh.NewOption("EPUB (.epub) (default) - Kobo, Apple Books, mobile readers, modern Kindle", string(model.FormatEPUB)),
				huh.NewOption("AZW3 (.azw3) - Amazon Kindle (KF8, rich formatting)", string(model.FormatAZW3)),
				huh.NewOption("MOBI (.mobi) - Legacy Kindle / Mobipocket readers", string(model.FormatMOBI)),
				huh.NewOption("HTML (.html) - Standalone offline webpage", string(model.FormatHTML)),
			).
			Value(&selected).
			Run()
		if err != nil {
			return "", err
		}
		return model.ParseFormat(selected)
	}

	fmt.Fprintln(p.Out, "Select output format:")
	fmt.Fprintln(p.Out, "  1) EPUB (.epub) [default]")
	fmt.Fprintln(p.Out, "  2) AZW3 (.azw3)")
	fmt.Fprintln(p.Out, "  3) MOBI (.mobi)")
	fmt.Fprintln(p.Out, "  4) HTML (.html)")
	for {
		fmt.Fprint(p.Out, "Format [1-4 or epub/azw3/mobi/html] (default: epub): ")
		line, err := p.readLine()
		if err != nil {
			return "", err
		}
		switch strings.ToLower(line) {
		case "", "1":
			return model.FormatEPUB, nil
		case "2":
			return model.FormatAZW3, nil
		case "3":
			return model.FormatMOBI, nil
		case "4":
			return model.FormatHTML, nil
		default:
			if f, parseErr := model.ParseFormat(line); parseErr == nil {
				return f, nil
			}
			fmt.Fprintf(p.Out, "Please enter 1-4 or one of: epub, azw3, mobi, html.\n")
		}
	}
}

// AskChapters asks which chapters/parts of the work to download.
// Returns the sorted 1-based chapter slice and whether all chapters are included.
func (p *Prompter) AskChapters(w *model.Work) ([]int, bool, error) {
	total := w.TotalChapters()
	if total <= 1 {
		fmt.Fprintln(p.Out, "Single-chapter work (1/1) - downloading the full work.")
		return []int{1}, true, nil
	}

	allNums := make([]int, total)
	for i := range allNums {
		allNums[i] = i + 1
	}

	if p.UseTUI {
		mode := "all"
		err := huh.NewSelect[string]().
			Title(fmt.Sprintf("Which parts do you want to download? (%d chapters available)", total)).
			Options(
				huh.NewOption(fmt.Sprintf("Entire work (All %d chapters) (default)", total), "all"),
				huh.NewOption("Enter chapter range (e.g. 1-5, 8, 10-)", "range"),
				huh.NewOption("Pick specific chapters from list", "pick"),
			).
			Value(&mode).
			Run()
		if err != nil {
			return nil, false, err
		}

		switch mode {
		case "all":
			return allNums, true, nil
		case "range":
			var expr string
			err := huh.NewInput().
				Title("Enter chapters or ranges").
				Description(fmt.Sprintf("1 to %d (e.g. 1-3, 5, 7-)", total)).
				Value(&expr).
				Validate(func(s string) error {
					_, err := model.ParseChapterSelection(s, total)
					return err
				}).
				Run()
			if err != nil {
				return nil, false, err
			}
			nums, err := model.ParseChapterSelection(expr, total)
			return nums, len(nums) == total, err
		case "pick":
			var opts []huh.Option[int]
			if len(w.ChapterIndex) > 0 {
				for _, cm := range w.ChapterIndex {
					label := cm.DisplayTitle()
					if cm.PublishDate != "" {
						label += " (" + cm.PublishDate + ")"
					}
					opts = append(opts, huh.NewOption(label, cm.Number))
				}
			} else {
				for _, n := range allNums {
					opts = append(opts, huh.NewOption(fmt.Sprintf("Chapter %d", n), n))
				}
			}
			var picked []int
			err := huh.NewMultiSelect[int]().
				Title("Select chapters (Space to toggle, Enter to confirm)").
				Options(opts...).
				Value(&picked).
				Validate(func(sel []int) error {
					if len(sel) == 0 {
						return fmt.Errorf("select at least one chapter")
					}
					return nil
				}).
				Run()
			if err != nil {
				return nil, false, err
			}
			sort.Ints(picked)
			return picked, len(picked) == total, nil
		}
	}

	fmt.Fprintf(p.Out, "Available chapters (%d):\n", total)
	if len(w.ChapterIndex) > 0 {
		for _, cm := range w.ChapterIndex {
			if cm.PublishDate != "" {
				fmt.Fprintf(p.Out, "  %s (%s)\n", cm.DisplayTitle(), cm.PublishDate)
			} else {
				fmt.Fprintf(p.Out, "  %s\n", cm.DisplayTitle())
			}
		}
	}
	for {
		fmt.Fprintf(p.Out, "Chapters to download [all or e.g. 1-%d, 1,3,5, default all]: ", min(3, total))
		line, err := p.readLine()
		if err != nil {
			return nil, false, err
		}
		if line == "" {
			return allNums, true, nil
		}
		// Allow bare single index shortcut or range expression.
		if n, convErr := strconv.Atoi(line); convErr == nil && n >= 1 && n <= total {
			return []int{n}, total == 1, nil
		}
		nums, parseErr := model.ParseChapterSelection(line, total)
		if parseErr != nil {
			fmt.Fprintf(p.Out, "Invalid selection: %v\n", parseErr)
			continue
		}
		return nums, len(nums) == total, nil
	}
}

// AskIncludeImages asks whether inline images should be downloaded and embedded.
func (p *Prompter) AskIncludeImages() (bool, error) {
	if p.UseTUI {
		include := true
		err := huh.NewConfirm().
			Title("Include inline images in the downloaded work?").
			Description("Yes downloads and embeds illustrations/dividers offline; No produces a smaller text-only file.").
			Affirmative("Yes, include images (default)").
			Negative("No, text only").
			Value(&include).
			Run()
		if err != nil {
			return false, err
		}
		return include, nil
	}

	for {
		fmt.Fprint(p.Out, "Include inline images in the work? [Y/n] (default: yes): ")
		line, err := p.readLine()
		if err != nil {
			return false, err
		}
		switch strings.ToLower(line) {
		case "", "y", "yes":
			return true, nil
		case "n", "no":
			return false, nil
		default:
			fmt.Fprintln(p.Out, "Please answer y or n.")
		}
	}
}

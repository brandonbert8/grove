package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// errPromptClosed reports stdin ending before an answer was given. The
// installer treats it as a clean cancellation rather than a crash.
var errPromptClosed = errors.New("input closed")

// Prompter asks line-oriented questions on a reader/writer pair. It is
// intentionally tiny and stdlib-only: the CLI stays dependency-free and
// prompts are trivial to unit test with a strings.Reader.
type Prompter struct {
	in  *bufio.Reader
	out io.Writer
}

// NewPrompter builds a Prompter reading answers from in and writing the
// questions to out (normally the command's stdout).
func NewPrompter(in io.Reader, out io.Writer) *Prompter {
	return &Prompter{in: bufio.NewReader(in), out: out}
}

// String asks for free text, returning def when the answer is empty.
func (p *Prompter) String(label, def string) (string, error) {
	suffix := ""
	if def != "" {
		suffix = " (" + def + ")"
	}
	if _, err := fmt.Fprintf(p.out, "%s%s: ", label, suffix); err != nil {
		return "", err
	}
	line, err := p.in.ReadString('\n')
	value := strings.TrimSpace(line)
	if err != nil {
		if value == "" {
			return "", errPromptClosed
		}
		// Accept a final answer without a trailing newline.
	}
	if value == "" {
		return def, nil
	}
	return value, nil
}

// Bool asks a yes/no question, accepting y/yes/n/no and returning def on
// an empty answer.
func (p *Prompter) Bool(label string, def bool) (bool, error) {
	hint := "Y/n"
	if !def {
		hint = "y/N"
	}
	for {
		answer, err := p.String(fmt.Sprintf("%s (%s)", label, hint), "")
		if err != nil {
			return false, err
		}
		switch strings.ToLower(answer) {
		case "":
			return def, nil
		case "y", "yes":
			return true, nil
		case "n", "no":
			return false, nil
		default:
			if _, err := fmt.Fprintln(p.out, "  Please answer y or n."); err != nil {
				return false, err
			}
		}
	}
}

// Int asks for an integer in [min, max], returning def on an empty
// answer and re-asking on invalid input.
func (p *Prompter) Int(label string, def, min, max int) (int, error) {
	for {
		answer, err := p.String(label, strconv.Itoa(def))
		if err != nil {
			return 0, err
		}
		n, convErr := strconv.Atoi(answer)
		if convErr == nil && n >= min && n <= max {
			return n, nil
		}
		if _, err := fmt.Fprintf(p.out, "  Enter a number between %d and %d.\n", min, max); err != nil {
			return 0, err
		}
	}
}

// validModulePath is a pragmatic Go module path check: non-empty, no
// whitespace or Windows separators, not absolute, no parent hops. Real
// validation still happens in `go mod tidy`.
func validModulePath(path string) bool {
	path = strings.TrimSpace(path)
	if path == "" || strings.ContainsAny(path, " \t\r\n\\") {
		return false
	}
	if strings.HasPrefix(path, "/") || strings.Contains(path, "..") {
		return false
	}
	return true
}

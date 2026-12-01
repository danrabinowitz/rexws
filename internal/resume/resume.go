// Package resume implements the reporting side of the OSC 7577 Program Resume
// Protocol (revision 0.5). A program that can bring itself back reports its
// resume command to the terminal, which may run it again after a restart.
//
// Reporting is best-effort. A missing token, a malformed token, an unusable
// argv, or an unavailable controlling terminal produces no output and no
// error; resumption is a hint and the terminal may ignore it.
package resume

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// EnvToken advertises OSC 7577 support. Its value is the token used to sign
// reports; it must never be printed, logged, stored, or passed to children.
const EnvToken = "OSC7577_TOKEN"

const (
	minTokenLen = 22
	maxTokenLen = 64
)

// Token returns the OSC 7577 token from the environment and whether it is
// usable. The protocol requires 22 to 64 characters from [A-Za-z0-9_-]; a
// missing or malformed token disables reporting.
func Token() (string, bool) {
	return validToken(os.Getenv(EnvToken))
}

func validToken(token string) (string, bool) {
	if len(token) < minTokenLen || len(token) > maxTokenLen {
		return "", false
	}
	for i := 0; i < len(token); i++ {
		c := token[i]
		switch {
		case c >= 'A' && c <= 'Z':
		case c >= 'a' && c <= 'z':
		case c >= '0' && c <= '9':
		case c == '_' || c == '-':
		default:
			return "", false
		}
	}
	return token, true
}

// NormalizeArgv prepares a raw process argument list for a report. A bare
// argv[0] stays a bare command name, an absolute path stays absolute, and a
// relative path such as "./rexws" is resolved to an absolute path because the
// protocol forbids a relative argv[0]. Later elements pass through unchanged.
func NormalizeArgv(args []string) ([]string, error) {
	if len(args) == 0 || args[0] == "" {
		return nil, errors.New("resume argv is empty")
	}
	out := make([]string, len(args))
	copy(out, args)
	first := out[0]
	switch {
	case filepath.IsAbs(first):
		// Keep an absolute path as reported.
	case strings.ContainsRune(first, filepath.Separator):
		abs, err := filepath.Abs(first)
		if err != nil {
			return nil, fmt.Errorf("resolve argv[0]: %w", err)
		}
		out[0] = abs
	case strings.HasPrefix(first, "-"):
		return nil, errors.New("resume argv[0] must not be a flag")
	default:
		// A bare command name is looked up on PATH when resumed.
	}
	for i, arg := range out {
		if err := validateText(arg, fmt.Sprintf("argv[%d]", i)); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// validateArgv0 enforces the protocol's program rule: a bare command name or
// an absolute path, never a relative path or a flag.
func validateArgv0(value string) error {
	switch {
	case filepath.IsAbs(value):
		return nil
	case strings.ContainsRune(value, filepath.Separator):
		return errors.New("resume argv[0] must be absolute")
	case strings.HasPrefix(value, "-"):
		return errors.New("resume argv[0] must not be a flag")
	default:
		return nil
	}
}

// Sequence returns one complete OSC 7577 sequence for the given report. The
// body ends with the mac key and the sequence uses ESC \ (ST) as its
// terminator. An empty cwd omits the cwd key; a non-empty cwd must be an
// absolute path.
func Sequence(token string, pid int, at time.Time, argv []string, cwd string) (string, error) {
	body, err := body(token, pid, at, argv, cwd)
	if err != nil {
		return "", err
	}
	return "\x1b]7577;" + body + "\x1b\\", nil
}

func body(token string, pid int, at time.Time, argv []string, cwd string) (string, error) {
	if _, ok := validToken(token); !ok {
		return "", errors.New("invalid OSC 7577 token")
	}
	if pid <= 0 {
		return "", errors.New("resume pid must be positive")
	}
	if len(argv) == 0 || argv[0] == "" {
		return "", errors.New("resume argv is empty")
	}
	if err := validateArgv0(argv[0]); err != nil {
		return "", err
	}
	encoded := make([]string, len(argv))
	for i, arg := range argv {
		if err := validateText(arg, fmt.Sprintf("argv[%d]", i)); err != nil {
			return "", err
		}
		encoded[i] = base64.StdEncoding.EncodeToString([]byte(arg))
	}

	var b strings.Builder
	b.WriteString("pid=")
	b.WriteString(strconv.Itoa(pid))
	b.WriteString(":time=")
	b.WriteString(strconv.FormatInt(at.Unix(), 10))
	b.WriteString(":argv=")
	b.WriteString(strings.Join(encoded, ","))
	if cwd != "" {
		if !filepath.IsAbs(cwd) {
			return "", errors.New("resume cwd is not absolute")
		}
		if err := validateText(cwd, "cwd"); err != nil {
			return "", err
		}
		b.WriteString(":cwd=")
		b.WriteString(base64.StdEncoding.EncodeToString([]byte(cwd)))
	}
	body := b.String()
	return body + ":mac=" + mac(body, token), nil
}

// mac is the plain SHA-256 of the body, one colon, and the token, as lowercase
// hexadecimal. It is deliberately not an HMAC.
func mac(body, token string) string {
	sum := sha256.Sum256([]byte(body + ":" + token))
	return hex.EncodeToString(sum[:])
}

// Send writes one report to w. It writes nothing and returns nil when the
// token is missing or malformed, so callers can use it without checking
// support first. An invalid report is an error rather than output the terminal
// would reject.
func Send(w io.Writer, token string, pid int, at time.Time, argv []string, cwd string) error {
	token, ok := validToken(token)
	if !ok {
		return nil
	}
	sequence, err := Sequence(token, pid, at, argv, cwd)
	if err != nil {
		return err
	}
	_, err = io.WriteString(w, sequence)
	return err
}

// Report sends one resume report for the calling process to the controlling
// terminal when the environment advertises OSC 7577 support. It writes once,
// before the TUI takes the alternate screen, and never sends clear.
func Report() {
	token, _ := Token()
	report(defaultTTY, token, os.Getpid(), time.Now(), os.Args)
}

func defaultTTY() (io.WriteCloser, error) {
	return os.OpenFile("/dev/tty", os.O_WRONLY, 0)
}

// report is Report with its inputs exposed for tests. Every failure is a
// silent no-op.
func report(open func() (io.WriteCloser, error), token string, pid int, at time.Time, args []string) {
	token, ok := validToken(token)
	if !ok {
		return
	}
	argv, err := NormalizeArgv(args)
	if err != nil {
		return
	}
	tty, err := open()
	if err != nil {
		return
	}
	defer tty.Close()
	_ = Send(tty, token, pid, at, argv, "")
}

// StripToken returns a copy of environ without OSC7577_TOKEN. Every program a
// reporting program starts must receive this environment so it cannot register
// a resume command of its own.
func StripToken(environ []string) []string {
	prefix := EnvToken + "="
	out := make([]string, 0, len(environ))
	for _, entry := range environ {
		if strings.HasPrefix(entry, prefix) {
			continue
		}
		out = append(out, entry)
	}
	return out
}

// validateText enforces the protocol's text rules for argv elements and cwd:
// valid UTF-8 with no control characters.
func validateText(value, what string) error {
	if !utf8.ValidString(value) {
		return fmt.Errorf("%s is not valid UTF-8", what)
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			return fmt.Errorf("%s contains a control character", what)
		}
	}
	return nil
}

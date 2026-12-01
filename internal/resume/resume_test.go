package resume

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The spec's examples use this token, and each mac below is the real hash for
// its report (OSC 7577 revision 0.5).
const specToken = "dummy-token-replace-me"

func TestMACSpecVectors(t *testing.T) {
	tests := map[string]struct {
		body string
		mac  string
	}{
		"neovim": {
			body: "pid=74877:time=1795543200:argv=bnZpbQ==,LVM=,L2hvbWUvdXNlci8ubG9jYWwvc3RhdGUvbnZpbS9zZXNzaW9ucy84ZjJjMWQudmlt",
			mac:  "9dbb99bfb856749a87563839d7ce9062818d78cf25909db93f309e0cd3b1909b",
		},
		"neovim clear": {
			body: "pid=74877:time=1795543200:clear=1",
			mac:  "c30603369f98fef581a4098be889175b0c74f0641e49f8b25f4326cb38f97c93",
		},
		"lazygit": {
			body: "pid=74877:time=1795543200:argv=bGF6eWdpdA==:cwd=L2hvbWUvdXNlci9zcmMvcHJvamVjdA==",
			mac:  "35cb909805c380336efd3689a125acc774a9dec8422a1d21492ebec06ca758e1",
		},
		"wrapper": {
			body: "pid=90412:time=1795543200:argv=cmVzdW1lLXdyYXA=,c3No,ZGV2Ym94",
			mac:  "e76149d0ba54a83570ffab0583867dacdfa23928ba9d18604f0badea88b62b65",
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			if got := mac(test.body, specToken); got != test.mac {
				t.Errorf("mac = %s, want %s", got, test.mac)
			}
		})
	}
}

func TestSequenceGolden(t *testing.T) {
	at := time.Unix(1795543200, 0)
	tests := []struct {
		name string
		pid  int
		argv []string
		cwd  string
		want string
	}{
		{
			name: "neovim",
			pid:  74877,
			argv: []string{"nvim", "-S", "/home/user/.local/state/nvim/sessions/8f2c1d.vim"},
			want: "\x1b]7577;pid=74877:time=1795543200:argv=bnZpbQ==,LVM=,L2hvbWUvdXNlci8ubG9jYWwvc3RhdGUvbnZpbS9zZXNzaW9ucy84ZjJjMWQudmlt:mac=9dbb99bfb856749a87563839d7ce9062818d78cf25909db93f309e0cd3b1909b\x1b\\",
		},
		{
			name: "lazygit",
			pid:  74877,
			argv: []string{"lazygit"},
			cwd:  "/home/user/src/project",
			want: "\x1b]7577;pid=74877:time=1795543200:argv=bGF6eWdpdA==:cwd=L2hvbWUvdXNlci9zcmMvcHJvamVjdA==:mac=35cb909805c380336efd3689a125acc774a9dec8422a1d21492ebec06ca758e1\x1b\\",
		},
		{
			name: "wrapper",
			pid:  90412,
			argv: []string{"resume-wrap", "ssh", "devbox"},
			want: "\x1b]7577;pid=90412:time=1795543200:argv=cmVzdW1lLXdyYXA=,c3No,ZGV2Ym94:mac=e76149d0ba54a83570ffab0583867dacdfa23928ba9d18604f0badea88b62b65\x1b\\",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := Sequence(specToken, test.pid, at, test.argv, test.cwd)
			if err != nil {
				t.Fatalf("Sequence: %v", err)
			}
			if got != test.want {
				t.Errorf("got  %q\nwant %q", got, test.want)
			}
		})
	}
}

func TestSequenceOmitsEmptyCwd(t *testing.T) {
	got, err := Sequence(specToken, 1, time.Unix(100, 0), []string{"rexws"}, "")
	if err != nil {
		t.Fatalf("Sequence: %v", err)
	}
	if strings.Contains(got, ":cwd=") {
		t.Errorf("sequence has a cwd key: %q", got)
	}
	if strings.Contains(got, ":clear=") {
		t.Errorf("sequence has a clear key: %q", got)
	}
	if strings.Count(got, "\x1b]7577;") != 1 {
		t.Errorf("sequence opener count = %d, want 1", strings.Count(got, "\x1b]7577;"))
	}
}

func TestSequenceRejectsInvalidInput(t *testing.T) {
	at := time.Unix(100, 0)
	tests := map[string]struct {
		token string
		pid   int
		argv  []string
		cwd   string
	}{
		"invalid token":  {token: "short", pid: 1, argv: []string{"rexws"}},
		"zero pid":       {token: specToken, pid: 0, argv: []string{"rexws"}},
		"empty argv":     {token: specToken, pid: 1},
		"empty argv0":    {token: specToken, pid: 1, argv: []string{""}},
		"relative argv0": {token: specToken, pid: 1, argv: []string{"./rexws"}},
		"flag argv0":     {token: specToken, pid: 1, argv: []string{"-rexws"}},
		"newline in arg": {token: specToken, pid: 1, argv: []string{"rexws", "bad\narg"}},
		"relative cwd":   {token: specToken, pid: 1, argv: []string{"rexws"}, cwd: "project"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := Sequence(test.token, test.pid, at, test.argv, test.cwd); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestSendNoTokenIsSilent(t *testing.T) {
	tokens := []string{
		"",
		"short",
		strings.Repeat("a", minTokenLen-1),
		strings.Repeat("a", maxTokenLen+1),
		strings.Repeat("a", minTokenLen) + "!",
		"not-a-valid-token-because-of-the$char",
	}
	for _, token := range tokens {
		var buf bytes.Buffer
		if err := Send(&buf, token, 1, time.Unix(100, 0), []string{"rexws"}, ""); err != nil {
			t.Errorf("Send(%q): %v", token, err)
		}
		if buf.Len() != 0 {
			t.Errorf("Send(%q) wrote %q, want nothing", token, buf.String())
		}
	}
}

func TestSendWritesOneSequence(t *testing.T) {
	var buf bytes.Buffer
	if err := Send(&buf, specToken, 42, time.Unix(1795543200, 0), []string{"rexws", "tui"}, ""); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if got := strings.Count(buf.String(), "\x1b]7577;"); got != 1 {
		t.Fatalf("reports written = %d, want 1 (%q)", got, buf.String())
	}
	if strings.Contains(buf.String(), ":clear=") {
		t.Errorf("Send wrote clear: %q", buf.String())
	}
}

func TestTokenBoundaries(t *testing.T) {
	for _, length := range []int{minTokenLen, maxTokenLen} {
		if _, ok := validToken(strings.Repeat("a", length)); !ok {
			t.Errorf("token of %d characters rejected", length)
		}
	}
	for _, token := range []string{"", strings.Repeat("a", minTokenLen-1), strings.Repeat("a", maxTokenLen+1), "abcdefghijklmnopqrstuv!", "abcdefghijklmnopqrstu "} {
		if _, ok := validToken(token); ok {
			t.Errorf("token %q accepted", token)
		}
	}
}

func TestNormalizeArgv(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{"bare name", []string{"rexws"}, []string{"rexws"}},
		{"bare name with subcommand", []string{"rexws", "tui"}, []string{"rexws", "tui"}},
		{"absolute path", []string{"/opt/rexws", "tui"}, []string{"/opt/rexws", "tui"}},
		{"relative path", []string{"./rexws"}, []string{filepath.Join(wd, "rexws")}},
		{"relative parent path", []string{"../bin/rexws"}, []string{filepath.Clean(filepath.Join(wd, "..", "bin", "rexws"))}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := NormalizeArgv(test.args)
			if err != nil {
				t.Fatalf("NormalizeArgv: %v", err)
			}
			if strings.Join(got, "\x00") != strings.Join(test.want, "\x00") {
				t.Errorf("got %#v, want %#v", got, test.want)
			}
		})
	}
}

func TestNormalizeArgvRejectsInvalidInput(t *testing.T) {
	tests := map[string][]string{
		"empty":       nil,
		"empty first": {""},
		"flag first":  {"-rexws"},
		"control":     {"rexws", "a\tb"},
	}
	for name, args := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := NormalizeArgv(args); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestStripToken(t *testing.T) {
	environ := []string{
		"A=1",
		"OSC7577_TOKEN=secret-token-value-here",
		"B=2",
		"OSC7577_TOKENX=keep",
		"C=OSC7577_TOKEN",
		"OSC7577_TOKEN=duplicate",
	}
	got := StripToken(environ)
	want := []string{"A=1", "B=2", "OSC7577_TOKENX=keep", "C=OSC7577_TOKEN"}
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("got %#v, want %#v", got, want)
	}
	if len(environ) != 6 || environ[1] != "OSC7577_TOKEN=secret-token-value-here" {
		t.Error("StripToken mutated its input")
	}
	if got := StripToken(nil); len(got) != 0 {
		t.Errorf("StripToken(nil) = %#v, want empty", got)
	}
}

func TestReportSkipsWhenTokenMissing(t *testing.T) {
	opened := false
	report(func() (io.WriteCloser, error) {
		opened = true
		return nil, errors.New("no tty")
	}, "", 1, time.Unix(100, 0), []string{"rexws"})
	if opened {
		t.Error("report opened the terminal without a token")
	}
}

func TestReportNoTTYIsSilent(t *testing.T) {
	report(func() (io.WriteCloser, error) {
		return nil, errors.New("no controlling terminal")
	}, specToken, 1, time.Unix(100, 0), []string{"rexws"})
}

func TestReportWritesOneSequence(t *testing.T) {
	var buf bytes.Buffer
	tty := nopWriteCloser{Writer: &buf}
	report(func() (io.WriteCloser, error) { return tty, nil }, specToken, 1234, time.Unix(1795543200, 0), []string{"rexws"})
	if got := strings.Count(buf.String(), "\x1b]7577;"); got != 1 {
		t.Fatalf("reports written = %d, want 1 (%q)", got, buf.String())
	}
}

func TestReportSkipsInvalidArgv(t *testing.T) {
	opened := false
	report(func() (io.WriteCloser, error) {
		opened = true
		return nopWriteCloser{Writer: io.Discard}, nil
	}, specToken, 1, time.Unix(100, 0), nil)
	if opened {
		t.Error("report opened the terminal with an empty argv")
	}
}

type nopWriteCloser struct {
	io.Writer
}

func (nopWriteCloser) Close() error { return nil }

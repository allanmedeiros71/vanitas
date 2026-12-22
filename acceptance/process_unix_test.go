//go:build unix

package acceptance

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/creack/pty"
	"github.com/cucumber/godog"
)

// processWait bounds a wait for the output of the separate process.
const processWait = 10 * time.Second

var (
	buildOnce sync.Once
	buildPath string
	buildErr  error
)

// vanitasBinary builds the binary once per test run, without CGO, from the module root.
func vanitasBinary() (string, error) {
	buildOnce.Do(func() {
		dir, err := os.MkdirTemp("", "vanitas-bin-")
		if err != nil {
			buildErr = err
			return
		}
		buildPath = filepath.Join(dir, "vanitas")
		cmd := exec.CommandContext(context.Background(), "go", "build", "-o", buildPath, "./cmd/vanitas")
		cmd.Dir = ".."
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			buildErr = fmt.Errorf("go build: %w\n%s", err, out)
		}
	})
	return buildPath, buildErr
}

// lockedBuffer collects what the process writes to its terminal.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) text() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return ansi.Strip(b.buf.String())
}

// procWorld is a vanitas process in a pseudo-terminal of 120x40.
type procWorld struct {
	w    *tuiWorld
	cmd  *exec.Cmd
	tty  *os.File
	out  *lockedBuffer
	done chan error
}

func (p *procWorld) start(args string) error {
	bin, err := vanitasBinary()
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(context.Background(), bin, strings.Fields(args)...)
	cmd.Env = append(os.Environ(), "VANITAS_CONFIG_DIR="+p.w.dir, "TERM=xterm-256color", "VANITAS_LOG=")
	for k, v := range p.w.env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 40, Cols: 120})
	if err != nil {
		return err
	}
	p.cmd, p.tty, p.out, p.done = cmd, tty, &lockedBuffer{}, make(chan error, 1)
	go func() { _, _ = io.Copy(p.out, tty) }()
	go func() { p.done <- cmd.Wait() }()
	return nil
}

func (p *procWorld) shows(text string) error {
	text = unescape(text)
	deadline := time.Now().Add(processWait)
	for !strings.Contains(p.out.text(), text) {
		if time.Now().After(deadline) {
			return fmt.Errorf("the process did not show %q within %v:\n%s", text, processWait, p.out.text())
		}
		time.Sleep(20 * time.Millisecond)
	}
	return nil
}

func (p *procWorld) write(b []byte) error {
	if p.tty == nil {
		return errors.New("no process is running")
	}
	_, err := p.tty.Write(b)
	return err
}

// keyBytes are the bytes a terminal sends for the keys the scenarios use.
var keyBytes = map[string][]byte{"ctrl+t": {0x14}, "ctrl+q": {0x11}, "enter": {'\r'}}

func (p *procWorld) sendKey(key string) error {
	b, ok := keyBytes[key]
	if !ok {
		return fmt.Errorf("no bytes known for the key %q", key)
	}
	return p.write(b)
}

func (p *procWorld) sendText(text string) error { return p.write([]byte(unescape(text))) }

func (p *procWorld) sendTerm() error {
	if p.cmd == nil {
		return errors.New("no process is running")
	}
	return p.cmd.Process.Signal(syscall.SIGTERM)
}

func (p *procWorld) exitsWithin(seconds int) error {
	if !p.waitDone(time.Duration(seconds) * time.Second) {
		return fmt.Errorf("the process did not exit within %d seconds:\n%s", seconds, p.out.text())
	}
	return nil
}

// waitDone reports whether the process exited within d; how it exited does not matter here.
func (p *procWorld) waitDone(d time.Duration) bool {
	select {
	case err := <-p.done:
		_ = err
		return true
	case <-time.After(d):
		return false
	}
}

// stop kills a process that is still running at the end of the scenario.
func (p *procWorld) stop() {
	if p.cmd != nil && p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
		p.waitDone(2 * time.Second)
	}
	if p.tty != nil {
		_ = p.tty.Close()
	}
	p.cmd, p.tty = nil, nil
}

// registerProcessSteps adds the steps of the scenarios that run vanitas as a separate process.
func registerProcessSteps(sc *godog.ScenarioContext, w *tuiWorld) {
	p := &procWorld{w: w}
	text := `"((?:[^"\\]|\\.)*)"`
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		p.stop()
		return ctx, nil
	})
	sc.Step(`^I start vanitas as a separate process with "([^"]*)"$`, p.start)
	sc.Step(`^the process shows `+text+`$`, p.shows)
	sc.Step(`^I send `+text+` to the process$`, p.sendKey)
	sc.Step(`^I send the text `+text+` to the process$`, p.sendText)
	sc.Step(`^I send SIGTERM to the process$`, p.sendTerm)
	sc.Step(`^the process exits within (\d+) seconds$`, p.exitsWithin)
}

func init() { processSteps = registerProcessSteps }
